package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed web
var webFS embed.FS

const appName = "SoccerCast"

// 시험용으로 빌드할 때만 -X main.testBuild=1 을 준다
var testBuild string

// 빌드할 때 -X main.version 으로 넣는다. 화면들이 이 값을 보고 새 버전으로 스스로 바꾼다
var version = "개발"

func appTitle() string {
	if managerBuild != "" {
		return appName + " 매니저"
	}
	if testBuild != "" {
		return appName + " Dev"
	}
	return appName
}

// 설정을 저장하는 폴더. Dev 버전은 예전 이름(Test)의 폴더를 그대로 써서 키와 설정이 이어진다
func dataName() string {
	if managerBuild != "" {
		return appName + " Manager"
	}
	if testBuild != "" {
		return appName + " Test"
	}
	return appName
}

type Config struct {
	SeenVer   string `json:"seenVer,omitempty"`   // 패치노트를 확인한 버전
	NoUpdate  bool   `json:"noUpdate,omitempty"`  // 실행할 때 업데이트하지 않기
	BadUpdate string `json:"badUpdate,omitempty"` // 마지막으로 적용한 버전
	Lan       bool   `json:"lan,omitempty"`       // 다른 컴퓨터의 OBS에서 보기
	LanKey    string `json:"lanKey,omitempty"`    // 그 주소에 넣는 암호
	Link      bool   `json:"link,omitempty"`      // 매니저 연결 켜기
	LinkCode  string `json:"linkCode,omitempty"`  // 매니저 프로그램이 넣은 초대 코드
	LinkAt    int64  `json:"linkAt,omitempty"`    // 그 코드를 넣은 시각
	LinkName  string `json:"linkName,omitempty"`  // 매니저 이름
	Key       string `json:"key"`
	Interval  int    `json:"interval"`         // 0 = 자동
	Source    string `json:"source"`           // 골 알림 기준: screen(기본) 또는 data
	Level     string `json:"level"`            // 화면으로 볼 때 데이터로 받을 것: lineup, scorer(기본), all
	Detail    bool   `json:"detail,omitempty"` // 이전 버전의 설정
}

func (c Config) level() string {
	switch {
	case c.Source == "data":
		return "all"
	case c.Level != "":
		return c.Level
	case c.Detail:
		return "all"
	}
	return "scorer"
}

type App struct {
	E       *Engine
	API     *APIClient
	Cfg     Config
	Names   *Names
	Presets []Preset // 이름을 붙여 저장한 설정
	feed    *Feeder
	demo    *Demo
	dir     string

	hubMu  sync.Mutex
	subs   map[chan []byte]bool
	dirty  chan struct{}
	saveMu sync.Mutex

	panels    int // 열려 있는 조작판 수
	panelEver int
	winDir    string
	winMu     sync.Mutex
	win       *os.Process // 우리가 연 프로그램 창
	own       bool
	updMu     sync.Mutex
	upd       UpdateState

	hotMu   sync.Mutex // 켜 둔 채로 업데이트
	hotKey  string
	handed  chan struct{}
	handing atomic.Bool
	back    chan net.Listener
	srvMu   sync.Mutex
	srv     *http.Server

	mascotMu sync.Mutex // 점수판 가운데 그림
	mascot   []byte
	mascotID string

	port   int
	lanMu  sync.Mutex
	lanSrv *http.Server // 다른 컴퓨터의 OBS용

	manager  bool // 매니저 프로그램이다
	linkDo   sync.Mutex
	linkMu   sync.Mutex
	linkCode string     // 방송 프로그램의 초대 코드. 저장하지 않고 켤 때마다 새로 만든다
	host     *linkHost  // 매니저를 받는 쪽
	guest    *linkGuest // 매니저 프로그램

	repMu   sync.Mutex // 다시보기로 쓰는 경기
	repID   int
	repSnap Snapshot
	obs     int // 방송 화면을 열어 둔 OBS 수

	fxMu    sync.Mutex
	fxCache map[string]fxEntry
	Scheds  []*Schedule
	eplURL  string // 시험용
}
type fxEntry struct {
	at   time.Time
	data []apiFixture
	err  error
}

func newApp(dir, base string) *App {
	a := &App{manager: managerBuild != "", back: make(chan net.Listener, 1), dir: dir, subs: map[chan []byte]bool{}, dirty: make(chan struct{}, 1), fxCache: map[string]fxEntry{},
		Names: &Names{Teams: map[string]TeamName{}, Players: map[string]string{}}, demo: &Demo{now: time.Now}}
	fresh := true
	for _, f := range []string{"config.json", "last.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			fresh = false
		}
	}
	a.load("config.json", &a.Cfg)
	a.initSeen(fresh)
	a.load("names.json", a.Names)
	a.load("presets.json", &a.Presets)
	a.loadScheds()
	if a.Names.Teams == nil {
		a.Names.Teams = map[string]TeamName{}
	}
	if a.Names.Players == nil {
		a.Names.Players = map[string]string{}
	}
	a.API = newAPI(base, a.Cfg.Key)
	if testBuild != "" && a.Cfg.Level == "" { // 시험은 횟수 제한이 없으므로 카드와 교체까지 본다
		a.Cfg.Level = "all"
	}
	a.E = newEngine(func(kind string, p any) {
		a.send(kind, p)
		if h := a.hostNow(); h != nil && kind == "alert" {
			if b, err := json.Marshal(p); err == nil {
				h.mu.Lock()
				n := h.count()
				h.mu.Unlock()
				if n > 0 {
					go h.send(linkMsg{T: "alert", D: b})
				}
			}
		}
	})
	a.restore()
	a.mascotLoad()
	if testBuild != "" && !hotStart && a.E.M.Mode != "replay" && a.E.M.Plan == "" && len(a.E.M.Events) == 0 { // 켜자마자 넣어 둔 경기로 시작한다
		a.E.M = newMatch()
		a.E.M.Mode, a.E.M.FixtureID = "replay", builtinReplay
	}
	a.feed = &Feeder{app: a, wake: make(chan struct{}, 1)}
	return a
}

// ---------- 저장 ----------

func (a *App) load(name string, v any) {
	if b, err := os.ReadFile(filepath.Join(a.dir, name)); err == nil {
		json.Unmarshal(b, v)
	}
}
func (a *App) save(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(a.dir, name)
	if err := os.WriteFile(p+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

type saved struct {
	At  int64
	M   Match
	V   View
	Ver int
	P   Predictions
}

func (a *App) restore() {
	var s saved
	a.load("last.json", &s)
	if s.At == 0 {
		return
	}
	if s.Ver < 3 { // 이전 버전에서 저장한 내용
		s.V.Scene, s.V.SideTeam = "side", "both"
	}
	if s.V.GoalFx == "" {
		s.V.GoalFx = "cast"
		if s.V.SmallGoal {
			s.V.GoalFx = "small"
		}
	}
	a.E.V = s.V
	ahead := (s.M.Plan != "" || s.M.Mode == "api") && s.M.Status == "NS" && (s.M.Kickoff == 0 || nowMs() < s.M.Kickoff+6*3600*1000) // 앞으로 할 경기는 남겨 둔다
	if nowMs()-s.At > 6*3600*1000 && !ahead || s.M.Mode == "demo" {
		return
	}
	a.E.M, a.E.P = s.M, s.P
	for i := range a.E.M.Teams {
		a.E.M.Teams[i].Logo = safeLogo(a.E.M.Teams[i].Logo)
	}
	if a.E.M.Notified == nil {
		a.E.M.Notified = map[string]bool{}
	}
	if a.E.M.Hidden == nil {
		a.E.M.Hidden = map[string]bool{}
	}
}

func (a *App) saveLast() {
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.E.mu.Lock()
	defer a.E.mu.Unlock()
	a.writeLast()
}

func (a *App) writeLast() {
	b, err := json.Marshal(saved{nowMs(), a.E.M, a.E.V, 3, a.E.P})
	if err != nil {
		return
	}
	p := filepath.Join(a.dir, "last.json")
	if os.WriteFile(p+".tmp", b, 0o600) == nil {
		os.Rename(p+".tmp", p)
	}
}

func (a *App) saver() {
	for range a.dirty {
		a.saveLast()
		time.Sleep(250 * time.Millisecond)
	}
}

// 창을 닫거나 Ctrl+C 를 누르면 마지막 상태를 저장하고 끝낸다
func (a *App) saveOnExit() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	<-c
	a.saveLast()
	os.Exit(0)
}

// ---------- 화면으로 보내기 ----------

func (a *App) send(kind string, p any) {
	b, err := json.Marshal(p)
	if err != nil {
		return
	}
	msg := []byte("event: " + kind + "\ndata: " + string(b) + "\n\n")
	a.hubMu.Lock()
	defer a.hubMu.Unlock()
	for c := range a.subs {
		select {
		case c <- msg:
		default:
		}
	}
}

func (a *App) obsCount() int {
	a.hubMu.Lock()
	defer a.hubMu.Unlock()
	return a.obs
}

func (a *App) snapshot() map[string]any {
	b := a.ownState()
	if a.manager {
		b = a.managerState(b)
	}
	return map[string]any{"raw": json.RawMessage(b)}
}

func (a *App) ownState() []byte {
	link := a.linkInfo()
	a.E.mu.Lock()
	defer a.E.mu.Unlock()
	m := a.E.M
	f := a.E.F
	f.HasKey = a.Cfg.Key != ""
	f.Speed, f.Source, f.Level = a.Cfg.Interval, a.Cfg.Source, a.Cfg.level()
	if f.Source == "" {
		f.Source = "screen"
	}
	if m.Mode == "manual" {
		f.State = "off"
	}
	f.Remaining, f.Limit = a.API.quota()
	f.KeyState, f.KeyPlan, f.KeyAt = a.API.keyState()
	// JSON으로 만든 뒤 잠금을 푼다 (슬라이스 공유 방지)
	b, _ := json.Marshal(map[string]any{
		"now": nowMs(), "mode": m.Mode, "fixtureId": m.FixtureID, "league": m.League, "theme": a.E.theme(), "kickoff": m.Kickoff, "plan": m.Plan, "status": m.Status,
		"teams": m.Teams, "score": a.E.scores(), "offset": m.Offset, "pen": m.Pen, "hasPen": m.HasPen,
		"clock": m.Clock, "rate": max(1, m.Rate), "events": m.Events, "synced": m.Synced, "preds": a.E.P.judged(a.E.scores(), m.Status), "predClosed": a.E.P.Closed, "view": a.E.V, "feed": f, "test": testBuild != "", "ver": version, "own": a.own, "update": a.updateState(), "autoUpdate": !a.Cfg.NoUpdate, "canUpdate": updateBase() != "", "replay": m.Replay, "obs": a.obsCount(), "lan": a.lanInfo(), "presets": a.Presets, "mascot": a.mascotNow(), "seenVer": a.Cfg.SeenVer, "link": link})
	return b
}

func (a *App) changed() {
	a.send("state", a.snapshot()["raw"])
	a.linkKick()
	select {
	case a.dirty <- struct{}{}:
	default:
	}
}

func (a *App) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "stream", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	c := make(chan []byte, 64)
	a.hubMu.Lock()
	a.subs[c] = true
	obs := strings.Contains(r.UserAgent(), "OBS/")
	panel := r.URL.Query().Get("panel") == "1"
	if obs {
		a.obs++
	}
	if panel {
		a.panels++
		a.panelEver++
	}
	a.hubMu.Unlock()
	if obs {
		a.changed()
	}
	defer func() {
		a.hubMu.Lock()
		delete(a.subs, c)
		if obs {
			a.obs--
		}
		if panel {
			a.panels--
		}
		a.hubMu.Unlock()
		if obs {
			a.changed()
		}
	}()
	fmt.Fprintf(w, "retry: 1000\nevent: state\ndata: %s\n\n", a.snapshot()["raw"])
	fl.Flush()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			if _, err := w.Write(b); err != nil {
				return
			}
			fl.Flush()
		case <-tick.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

// ---------- 명령 ----------

type Cmd struct {
	Cmd     string       `json:"cmd"`
	Side    int          `json:"side"`
	N       int          `json:"n"`
	M       int          `json:"m"`
	S       string       `json:"s"`
	Key     string       `json:"key"`
	Event   *Event       `json:"event"`
	Silent  bool         `json:"silent"`
	Team    *Team        `json:"team"`
	View    *View        `json:"view"`
	Swap    bool         `json:"swap"`
	Preds   []Prediction `json:"preds"`
	Presets []Preset     `json:"presets"`
	Kit     *Kit         `json:"kit"`
}

var colorStates = map[string]bool{"NS": true, "1H": true, "HT": true, "2H": true, "BT": true, "ET1": true, "ET2": true, "P": true, "FT": true, "INT": true}

func clean(s string, n int) string {
	s = strings.TrimSpace(strings.Join(strings.Fields(s), " "))
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

func (a *App) run(c Cmd) error {
	if c.Side != 0 && c.Side != 1 {
		return errors.New("팀 값이 올바르지 않습니다")
	}
	e := a.E
	e.mu.Lock()
	defer e.mu.Unlock()
	m := &e.M
	poke := false
	defer func() {
		if poke {
			a.feed.poke()
		}
	}()
	switch c.Cmd {
	case "status":
		if !colorStates[c.S] {
			return errors.New("알 수 없는 경기 상태입니다")
		}
		e.setStatus(c.S)
	case "clockToggle":
		e.setClock(e.elapsedMs(), !m.Clock.Running)
		m.Clock.Touched = true
	case "clockAdd": // 초
		e.setClock(e.elapsedMs()+int64(c.N)*1000, m.Clock.Running)
		m.Clock.Touched = true
	case "clockSet":
		e.setClock(int64(c.N)*1000, m.Clock.Running)
		m.Clock.Touched = true
	case "added":
		m.Clock.Added = min(max(c.N, 0), 30)
	case "event":
		if c.Event == nil {
			return errors.New("기록 내용이 없습니다")
		}
		ev := *c.Event
		switch ev.Kind {
		case "goal", "pen", "own", "penmiss", "yellow", "red", "sub", "var":
		default:
			return errors.New("알 수 없는 기록입니다")
		}
		if ev.Side != 0 && ev.Side != 1 {
			return errors.New("팀 값이 올바르지 않습니다")
		}
		ev.Player, ev.Assist, ev.Note = clean(ev.Player, 30), clean(ev.Assist, 30), clean(ev.Note, 40)
		// 골 창을 여는 사이에 화면 읽기나 다른 사람이 같은 골을 먼저 넣었으면 점수를 또 올리지 않는다
		if isGoal(ev.Kind) && c.N > 0 && e.score(ev.Side) >= c.N {
			if last := e.lastGoal(ev.Side); last != nil && last.Manual && last.Player == "" && (ev.Player != "" || ev.PID != 0) {
				e.setScorer(last.Key, ev)
				return nil
			}
			if ev.Player == "" && ev.PID == 0 {
				return errors.New("이 골은 방금 방송에 들어갔습니다. 점수를 또 올리지 않았습니다")
			}
			return errors.New("이 골은 방금 득점자까지 들어갔습니다. 경기 기록을 확인하세요")
		}
		e.manualEvent(ev, c.Silent)
		a.askScorer()
	case "source":
		if c.S != "screen" && c.S != "data" {
			return errors.New("골 알림 방식을 다시 고르세요")
		}
		if c.Key != "" && c.Key != "lineup" && c.Key != "scorer" && c.Key != "all" {
			return errors.New("데이터로 받을 것을 다시 고르세요")
		}
		a.Cfg.Source = c.S
		if c.Key != "" {
			a.Cfg.Level, a.Cfg.Detail = c.Key, false
		}
		m.Quiet = m.Mode == "api" || m.Mode == "replay"
		poke = m.Quiet
		return a.save("config.json", a.Cfg)
	case "screenStart":
		m.Screen = ScreenState{}
	case "screenAlive": // 점수판을 계속 읽고 있다
		m.ScreenAt = nowMs()
	case "screenScore":
		if c.N < 0 || c.N > 19 || c.M < 0 || c.M > 19 {
			return errors.New("읽은 점수가 올바르지 않습니다")
		}
		e.screenScore(c.N, c.M)
		a.askScorer()
	case "screenClock":
		if c.N < 0 || c.N > 130*60 {
			return errors.New("읽은 시간이 올바르지 않습니다")
		}
		e.screenClock(c.N)
	case "setScorer":
		if c.Event == nil {
			return errors.New("선수를 고르세요")
		}
		in := *c.Event
		in.Player, in.Assist = clean(in.Player, 30), clean(in.Assist, 30)
		if !e.setScorer(c.Key, in) {
			return errors.New("이 골의 득점자는 바꿀 수 없습니다")
		}
	case "predAdd":
		if len(c.Preds) == 0 {
			return errors.New("예측을 입력하세요")
		}
		return e.P.add(c.Preds)
	case "predDel":
		e.P.remove(c.N)
	case "predClose":
		e.P.Closed = c.N == 1
	case "predClear":
		e.P = Predictions{}
	case "predWinners":
		return e.announceWinners()
	case "deleteEvent":
		e.deleteEvent(c.Key)
	case "replayAlert":
		for i := range m.Events {
			if m.Events[i].Key == c.Key {
				k := m.Events[i].Kind
				if isGoal(k) {
					k = "goal"
				}
				ev := m.Events[i]
				e.alert(k, ev.Side, &ev, ev.Note)
			}
		}
	case "score": // 알림 없이 점수만 고침
		if e.score(c.Side)+c.N >= 0 && abs(c.N) == 1 {
			m.Offset[c.Side] += c.N
		}
	case "resync":
		m.Offset, m.Pending, m.Skip, m.DropAt, m.Link = [2]int{}, [2]int{}, [2]int{}, [2]int64{}, nil
		m.PenManual = false
		m.Hidden = map[string]bool{}
		kept := []Event{}
		for _, ev := range m.Events {
			if !ev.Manual {
				kept = append(kept, ev)
			}
		}
		m.Events = kept
		m.Synced = false
		m.LineupEdit = [2]bool{}
		poke = true
	case "pen":
		m.HasPen, m.PenManual = true, true
		m.Pen[c.Side] = max(m.Pen[c.Side]+c.N, 0)
	case "penHide":
		m.HasPen, m.PenManual, m.Pen = false, true, [2]int{}
	case "team":
		if c.Team == nil {
			return errors.New("팀 정보가 없습니다")
		}
		t := &m.Teams[c.Side]
		name, short := clean(c.Team.Name, 24), clean(c.Team.Short, 10)
		if name == "" {
			return errors.New("팀 이름을 입력하세요")
		}
		if short == "" {
			short = clean(name, 6)
		}
		if !hexRe.MatchString(c.Team.Color) {
			return errors.New("팀 색이 올바르지 않습니다")
		}
		t.Name, t.Short = name, short
		if !strings.EqualFold(c.Team.Color, t.Color) { // 직접 고른 색은 유니폼 색으로 덮지 않는다
			t.Color, t.Base, t.OwnColor = c.Team.Color, "", true
		}
		if m.Mode != "api" && m.Mode != "demo" && m.Plan == "" { // 이름을 적어 넣으면 그 팀의 유니폼을 찾는다
			if t.KitTeam != "" && t.KitTeam != kitKey(*t) && kitFile.Teams[kitKey(*t)].Home != nil {
				t.KitSel, t.KitTeam = "auto", ""
			}
			e.autoKits(a.Names)
		}
		if m.Mode == "api" || m.Plan != "" && t.ID != 0 {
			col := t.Color
			if t.Base != "" { // 오늘 유니폼 색은 팀 색으로 저장하지 않는다
				col = a.Names.Teams[strconv.Itoa(t.ID)].Color
			}
			a.Names.Teams[strconv.Itoa(t.ID)] = TeamName{t.Name, t.Short, col}
			return a.save("names.json", a.Names)
		}
	case "lineup":
		if c.Team == nil || len(c.Team.XI) > 11 || len(c.Team.Bench) > 30 {
			return errors.New("선발은 11명, 교체는 30명까지 입력할 수 있습니다")
		}
		a.setLineup(c.Side, *c.Team)
		if m.Mode == "api" {
			return a.save("names.json", a.Names)
		}
	case "view":
		if c.View == nil {
			return errors.New("화면 설정이 없습니다")
		}
		sync := e.V.NoKitColor != c.View.NoKitColor
		e.V = c.View.valid()
		if sync {
			e.kitColors()
		}
	case "scene":
		v := e.V
		v.Scene = c.S
		if v = v.valid(); v.Scene != c.S {
			return errors.New("고를 수 없는 화면입니다")
		}
		e.V = v
	case "link", "linkNew":
		if c.Cmd == "link" {
			a.Cfg.Link = c.N == 1
		}
		a.linkCode, a.Cfg.LinkCode = newCode(), ""
		go a.linkApply()
		return a.save("config.json", a.Cfg)
	case "kit", "kitSave", "kitReset":
		return a.kitCmd(c)
	case "presetSave":
		return a.presetSave(c.S)
	case "presetDel":
		return a.presetDel(c.S)
	case "presetImport":
		return a.presetImport(c.Presets)
	case "presetLoad", "presetReset":
		var moved bool
		var err error
		if c.Cmd == "presetReset" {
			p := Preset{View: defaultView()}
			if testBuild != "" {
				p.Level = "all"
			}
			moved, err = a.apply(p)
		} else {
			moved, err = a.presetLoad(c.S)
		}
		if moved {
			m.Quiet = m.Mode == "api" || m.Mode == "replay"
			poke = m.Quiet
		}
		return err
	case "league":
		m.League = clean(c.S, 30)
	case "epl":
		if err := a.eplPick(c.S); err != nil {
			return err
		}
		poke = true
		go a.eplLink(20 * time.Minute)
	case "manual":
		e.newGame(newMatch())
		e.F = Feed{}
		poke = true
	case "demo":
		e.newGame(newMatch())
		m.Mode, m.FixtureID, m.Rate = "demo", 1, demoRate
		a.demo.reset()
		e.F = Feed{State: "wait"}
		poke = true
	case "replayGo": // 다시보기를 N초 위치로. S는 전후반
		if m.Mode != "replay" || m.Replay == nil {
			return errors.New("시험할 경기를 먼저 고르세요")
		}
		if _, capm := periodBase(c.S); capm == 0 || c.N < 0 || c.N > 130*60 {
			return errors.New("옮길 위치가 올바르지 않습니다")
		}
		full, err := a.replaySource(m.FixtureID)
		if err != nil {
			return err
		}
		e.replaySeek(full, a.Names, c.N, c.S)
	case "replayReady":
		if m.Replay != nil && m.Replay.Seek {
			e.replayReady()
		}
	case "select":
		if c.N <= 0 {
			return errors.New("경기를 다시 선택하세요")
		}
		e.newGame(newMatch())
		m.Mode, m.FixtureID = "api", c.N
		if c.S == "replay" {
			m.Mode = "replay"
		}
		e.F = Feed{State: "wait"}
		poke = true
	case "discord": // 평소 쓰는 브라우저로 연다. 프로그램 창은 로그인이 따로라서 쓰지 않는다
		openBrowser("https://discord.com/channels/@me")
	case "notesSeen":
		a.Cfg.SeenVer = version
		return a.save("config.json", a.Cfg)
	case "show": // 방송 화면에 시험으로 띄워 본다. 경기 기록에는 남지 않는다
		switch c.S {
		case "goal", "late", "own", "yellow", "red", "sub", "cancel", "var", "winners":
			a.send("test", c.S)
		default:
			return errors.New("시험할 수 없는 알림입니다")
		}
	case "updCheck":
		go a.lookUpdate(true)
	case "autoUpdate":
		a.Cfg.NoUpdate = c.N != 1
		return a.save("config.json", a.Cfg)
	case "lan":
		if c.N == 1 {
			if err := a.lanStart(); err != nil {
				return err
			}
		} else {
			a.lanStop()
		}
		a.Cfg.Lan = c.N == 1
		return a.save("config.json", a.Cfg)
	case "refresh":
		poke = true
	case "interval":
		if c.N != 0 && c.N < 5 {
			return errors.New("갱신 간격은 5초 이상이어야 합니다")
		}
		a.Cfg.Interval = c.N
		poke = m.Mode == "api"
		return a.save("config.json", a.Cfg)
	default:
		return errors.New("알 수 없는 명령입니다")
	}
	return nil
}

// 득점자를 모르는 골이 생기면 데이터가 들어올 시간을 조금 두고 조회를 시작한다
func (a *App) askScorer() {
	_, limit := a.API.quota()
	lv, wait := a.Cfg.level(), 10*time.Second
	if limit >= 1000 { // 유료 요금제는 바로 찾기 시작한다
		wait = 3 * time.Second
	}
	if a.E.M.Mode == "api" && (lv == "scorer" || lv == "all" && limit >= 1000) && a.E.scorerNeeded() > 0 {
		time.AfterFunc(wait, a.feed.poke)
	}
}

// 명단에 직접 적어 넣은 선수의 번호. 데이터의 선수 번호는 100000 을 넘기도 한다
func typedID(id int) bool { return id >= 100000 && id < 102000 }

func (a *App) setLineup(side int, in Team) {
	m := &a.E.M
	t := &m.Teams[side]
	old := map[int]Player{}
	for _, p := range append(append([]Player{}, t.XI...), t.Bench...) {
		old[p.ID] = p
	}
	next := 100000 + side*1000
	for id := range old {
		if id >= next && id < 100000+(side+1)*1000 {
			next = id
		}
	}
	formChanged := clean(in.Formation, 12) != t.Formation
	fix := func(ps []Player) []Player {
		out := []Player{}
		for _, p := range ps {
			p.Name = clean(p.Name, 30)
			if p.Name == "" {
				continue
			}
			o, ok := old[p.ID]
			if ok {
				p.Orig, p.Row, p.Col, p.Pos = o.Orig, o.Row, o.Col, o.Pos
				if m.Mode == "api" && p.Name != o.Name && !typedID(p.ID) {
					a.Names.Players[strconv.Itoa(p.ID)] = p.Name
				}
			} else {
				next++
				p.ID, p.Row, p.Col = next, 0, 0
			}
			out = append(out, p)
		}
		return out
	}
	added := len(in.XI) != len(t.XI)
	t.XI, t.Bench = fix(in.XI), fix(in.Bench)
	t.Formation, t.Coach = clean(in.Formation, 12), clean(in.Coach, 30)
	if formChanged || added {
		gridFromFormation(t)
	} else {
		ensureGrid(t)
	}
	m.LineupEdit[side] = true
	// 이미 표시된 기록의 이름도 함께 바꾼다
	for i := range m.Events {
		ev := &m.Events[i]
		if p := a.E.findPlayer(a.E.playerSide(*ev), ev.PID); p != nil {
			ev.Player = p.Name
		}
		if p := a.E.findPlayer(a.E.playerSide(*ev), ev.AID); p != nil {
			ev.Assist = p.Name
		}
	}
}

// ---------- HTTP ----------

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(400)
		v = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(v)
}

// 하루치 경기를 받아 둔다. 실패도 잠깐 기억해 횟수를 아낀다
func (a *App) dayFixtures(date string, maxAge time.Duration) error {
	a.fxMu.Lock()
	defer a.fxMu.Unlock()
	c, ok := a.fxCache[date]
	if c.err != nil { // 막힌 조회를 되풀이하면 횟수만 줄어든다
		if maxAge = min(maxAge, 5*time.Minute); errors.As(c.err, new(planError)) {
			maxAge = max(maxAge, 30*time.Minute)
		}
	}
	if ok && time.Since(c.at) <= maxAge {
		return c.err
	}
	d, err := a.API.fixtures(date)
	a.fxCache[date] = fxEntry{time.Now(), d, err}
	if err != nil {
		return err
	}
	a.eplFixes(d)
	return nil
}

func (a *App) listFixtures(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if _, err := time.Parse("2006-01-02", date); err != nil {
		reply(w, nil, errors.New("날짜를 다시 선택하세요"))
		return
	}
	if a.API.Key == "" {
		reply(w, nil, errors.New("먼저 API 키를 입력하세요"))
		return
	}
	maxAge := 10 * time.Minute
	if r.URL.Query().Get("fresh") == "1" {
		maxAge = 10 * time.Second
	}
	if err := a.dayFixtures(date, maxAge); err != nil {
		reply(w, nil, err)
		return
	}
	a.fxMu.Lock()
	defer a.fxMu.Unlock()
	c := a.fxCache[date]
	type row struct {
		ID      int    `json:"id"`
		Time    int64  `json:"time"`
		League  string `json:"league"`
		Country string `json:"country"`
		Major   bool   `json:"major"`
		Home    string `json:"home"`
		Away    string `json:"away"`
		Search  string `json:"search"`
		Status  string `json:"status"`
		Min     int    `json:"min"`
		Score   [2]int `json:"score"`
	}
	rows := []row{}
	a.E.mu.Lock()
	for _, f := range c.data {
		_, major := leagueDict[f.League.ID]
		h, aw := a.Names.team(f.Teams.Home.ID, f.Teams.Home.Name).Name, a.Names.team(f.Teams.Away.ID, f.Teams.Away.Name).Name
		el := ip(f.Fixture.Status.Elapsed)
		rows = append(rows, row{f.Fixture.ID, f.Fixture.Timestamp * 1000, leagueName(f.League.ID, f.League.Name), f.League.Country, major, h, aw,
			strings.ToLower(strings.Join([]string{h, aw, f.Teams.Home.Name, f.Teams.Away.Name, leagueName(f.League.ID, f.League.Name), f.League.Name, f.League.Country}, " ")),
			mapStatus(f.Fixture.Status.Short, el), el, [2]int{ip(f.Goals.Home), ip(f.Goals.Away)}})
	}
	a.E.mu.Unlock()
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Major != rows[j].Major {
			return rows[i].Major
		}
		return rows[i].Time < rows[j].Time
	})
	rem, lim := a.API.quota()
	reply(w, map[string]any{"rows": rows, "remaining": rem, "limit": lim}, nil)
}

// 저장된 키로 계정 상태를 물어본다. 이 조회는 하루 횟수에 들어가지 않는다
func (a *App) checkKey(w http.ResponseWriter, r *http.Request) {
	a.E.mu.Lock()
	has := a.Cfg.Key != ""
	a.E.mu.Unlock()
	if !has {
		reply(w, nil, errors.New("먼저 API 키를 넣으세요"))
		return
	}
	_, _, _, err := a.API.account()
	a.changed()
	reply(w, map[string]bool{"ok": true}, err)
}

func (a *App) setKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
	key := strings.TrimSpace(in.Key)
	if key == "" {
		a.E.mu.Lock()
		a.Cfg.Key, a.API.Key = "", ""
		a.API.mu.Lock()
		a.API.State, a.API.Plan, a.API.Remaining, a.API.Limit = "", "", -1, -1
		a.API.mu.Unlock()
		err := a.save("config.json", a.Cfg)
		a.E.mu.Unlock()
		a.changed()
		reply(w, map[string]any{"ok": true}, err)
		return
	}
	probe := newAPI(a.API.Base, key)
	plan, used, limit, err := probe.account()
	if err != nil {
		reply(w, nil, err)
		return
	}
	a.E.mu.Lock()
	a.Cfg.Key, a.API.Key = key, key
	a.API.mu.Lock()
	a.API.Remaining, a.API.Limit = limit-used, limit
	a.API.State, a.API.Plan, a.API.Checked = "ok", plan, nowMs()
	a.API.mu.Unlock()
	err = a.save("config.json", a.Cfg)
	a.E.mu.Unlock()
	a.changed()
	a.feed.poke()
	reply(w, map[string]any{"plan": plan, "remaining": limit - used, "limit": limit}, err)
}

func (a *App) handler() http.Handler {
	web, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	page := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, _ := fs.ReadFile(web, name)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(b)
		}
	}
	mux.HandleFunc("GET /{$}", page("panel.html"))
	mux.HandleFunc("GET /overlay", page("overlay.html"))
	mux.HandleFunc("GET /practice", page("practice.html"))
	files := http.FileServer(http.FS(web))
	static := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") { // 파일 목록은 보여 주지 않는다
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	mux.Handle("GET /guide", http.RedirectHandler("/manual", http.StatusFound)) // 예전 주소
	mux.HandleFunc("GET /manual", func(w http.ResponseWriter, r *http.Request) {
		b, _ := fs.ReadFile(web, "manual.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		dev := ""
		if testBuild != "" {
			dev = replayGuide
		}
		strings.NewReplacer("<!--v-->", version+" 기준", "<!--dev-->", dev).WriteString(w, string(b))
	})
	mux.Handle("GET /manual/", static)
	mux.HandleFunc("GET /manual.pdf", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})
	mux.Handle("GET /fonts/", static)
	for _, f := range []string{"recog.js", "scan.js", "model.json", "kit.js", "licenses.txt"} {
		mux.HandleFunc("GET /"+f, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-cache")
			static.ServeHTTP(w, r)
		})
	}
	mux.HandleFunc("GET /stream", a.stream)
	mux.HandleFunc("GET /mascot", a.mascotGet)
	mux.HandleFunc("POST /api/mascot", a.mascotSet)
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"app": appTitle(), "ver": version, "pid": os.Getpid()}, nil)
	})
	mux.HandleFunc("GET /api/kits", func(w http.ResponseWriter, r *http.Request) {
		a.E.mu.Lock()
		defer a.E.mu.Unlock()
		reply(w, map[string]any{"season": kitFile.Season, "teams": kitFile.Teams, "user": a.Names.Kits, "keys": [2]string{kitKey(a.E.M.Teams[0]), kitKey(a.E.M.Teams[1])}}, nil)
	})
	mux.HandleFunc("GET /api/link", func(w http.ResponseWriter, r *http.Request) { // 이 컴퓨터의 조작판만 볼 수 있다
		a.E.mu.Lock()
		defer a.E.mu.Unlock()
		get := ""
		if repo != "" {
			get = "https://github.com/" + repo + "/releases/latest/download/" + managerFile
		}
		code := a.linkCode
		if a.manager {
			code = a.Cfg.LinkCode
		}
		reply(w, map[string]string{"code": code, "name": a.Cfg.LinkName, "get": get}, nil)
	})
	mux.HandleFunc("GET /api/notes", func(w http.ResponseWriter, r *http.Request) { reply(w, patchNotes(), nil) })
	mux.HandleFunc("GET /api/fixtures", a.listFixtures)
	mux.HandleFunc("GET /api/epl", a.eplList)
	mux.HandleFunc("GET /updating", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, updatingHTML)
	})
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) { reply(w, a.updateState(), nil) })
	mux.HandleFunc("POST /api/handover", a.handover)
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) { // 새 버전을 실행하면 이전 것이 자리를 비켜 준다
		reply(w, map[string]bool{"ok": true}, nil)
		time.AfterFunc(200*time.Millisecond, a.quit)
	})
	mux.HandleFunc("POST /api/show", func(w http.ResponseWriter, r *http.Request) { // 프로그램을 한 번 더 실행했다
		reply(w, map[string]bool{"ok": true}, nil)
		if a.own && a.panelCount() == 0 {
			go a.runWindow(fmt.Sprintf("http://localhost:%d", a.port))
		}
	})
	mux.HandleFunc("POST /api/key", a.setKey)
	mux.HandleFunc("POST /api/keycheck", a.checkKey)
	mux.HandleFunc("POST /api/cmd", func(w http.ResponseWriter, r *http.Request) {
		var c Cmd
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18)).Decode(&c); err != nil {
			reply(w, nil, errors.New("명령을 읽을 수 없습니다"))
			return
		}
		if c.Cmd == "updNow" {
			err := a.hotUpdate()
			if err == nil {
				a.changed()
			}
			reply(w, map[string]bool{"ok": true}, err)
			return
		}
		run := a.run
		if a.manager {
			run = a.managerRun
		}
		err := run(c)
		if err == nil {
			a.changed()
		}
		reply(w, map[string]bool{"ok": true}, err)
	})
	// 다른 웹사이트가 이 프로그램을 조작하거나 엿보지 못하게 막는다
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && host != "127.0.0.1" {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.Method != "GET" {
			if o := r.Header.Get("Origin"); (o != "" && o != "http://"+r.Host) || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "forbidden", 403)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func openBrowser(u string) {
	switch runtime.GOOS {
	case "windows":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	case "darwin":
		exec.Command("open", u).Start()
	default:
		exec.Command("xdg-open", u).Start()
	}
}

func runningApp(port int) (app, ver string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/api/ping", port), nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", ""
	}
	defer res.Body.Close()
	var v map[string]string
	json.NewDecoder(io.LimitReader(res.Body, 1000)).Decode(&v)
	return v["app"], v["ver"]
}

// 켜져 있는 다른 버전을 끄고 그 자리를 이어받는다. 끄는 기능이 없는 예전 버전이면 nil
func takeOver(port int, u string) net.Listener {
	c := http.Client{Timeout: 2 * time.Second}
	res, err := c.Post(u+"/api/quit", "application/json", strings.NewReader("{}"))
	if err != nil {
		return nil
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		return nil
	}
	for i := 0; i < 30; i++ {
		time.Sleep(200 * time.Millisecond)
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			return ln
		}
	}
	return nil
}

var hotStart bool // 켜 둔 채로 업데이트해서 켜졌다

func main() {
	port := 7780
	if managerBuild != "" {
		port = 7782 // 방송 프로그램과 한 컴퓨터에서 함께 켤 수 있다
	}
	if v, err := strconv.Atoi(os.Getenv("SOCCERCAST_PORT")); err == nil {
		port = v
	}
	base := apiBase
	if v := os.Getenv("SOCCERCAST_API"); v != "" {
		base = v // 시험용
	}
	dir := os.Getenv("SOCCERCAST_DIR")
	if dir == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			fatal("설정을 저장할 폴더를 찾지 못했습니다: " + err.Error())
		}
		dir = filepath.Join(root, dataName())
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fatal("설정을 저장할 폴더를 만들지 못했습니다: " + err.Error())
	}
	u := fmt.Sprintf("http://localhost:%d", port)
	var ln net.Listener
	var err error
	var hot handover
	if key := os.Getenv(hotEnv); key != "" { // 켜 둔 채로 업데이트: 이전 프로그램이 기다리고 있다
		os.Unsetenv(hotEnv)
		hotStart = true
		if hot, ln, err = takeHandover(port, key); err != nil {
			os.Exit(1) // 이전 프로그램이 알아채고 이어서 한다
		}
	} else {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	}
	if err != nil {
		other, ver := runningApp(port)
		if other == appTitle() && ver == version { // 이미 켜져 있으면 그 창을 앞으로
			if !focusWindow(appTitle() + " " + winTitle) {
				if res, err := http.Post(u+"/api/show", "application/json", strings.NewReader("{}")); err == nil {
					res.Body.Close()
				}
			}
			return
		}
		if strings.HasPrefix(other, appName) {
			ln = takeOver(port, u)
			if ln == nil {
				fatal("이전 " + other + " 프로그램이 아직 켜져 있습니다. 검은 창을 닫고 다시 실행하세요.")
			}
		}
	}
	if ln == nil {
		fatal(fmt.Sprintf("%d번 포트를 다른 프로그램이 쓰고 있습니다. 그 프로그램을 닫고 다시 실행하세요.", port))
	}
	a := newApp(dir, base)
	a.linkCode = hot.Code
	a.port, a.winDir, a.own = port, windowDir(dir), os.Getenv("SOCCERCAST_NOBROWSER") == "" && findBrowser() != ""
	if f, err := os.Create(filepath.Join(dir, "crash.txt")); err == nil { // 창이 없으니 오류는 파일로 남긴다
		debug.SetCrashOutput(f, debug.CrashOptions{})
		f.Close()
	}
	if a.Cfg.Lan {
		if err := a.lanStart(); err != nil {
			fmt.Println("다른 컴퓨터의 OBS용 주소: " + err.Error())
		}
	}
	if !a.manager {
		go a.feed.loop()
		go a.eplLoop()
		go a.namesLoop()
		if a.Cfg.Key != "" { // 켜자마자 키가 되는지 보인다
			go func() { a.API.account(); a.changed() }()
		}
		if a.Cfg.Link {
			go a.linkApply()
		}
	} else if code, ok := cleanCode(a.Cfg.LinkCode); ok && nowMs()-a.Cfg.LinkAt < 6*3600*1000 { // 방송 도중 잠깐 껐다 켠 것이면 그대로 이어 준다
		go a.guestJoin(code, a.Cfg.LinkName)
	}
	go a.saver()
	go a.saveOnExit()
	if testBuild != "" {
		fmt.Println("[Dev] 지난 경기 다시보기로 골 알림을 시험하는 프로그램입니다.")
	}
	fmt.Println("버전 " + version)
	fmt.Println("축구 입중계 프로그램이 켜졌습니다. 방송하는 동안 이 창을 닫지 마세요.")
	fmt.Println()
	fmt.Println("  조작판       " + u)
	fmt.Println("  방송 화면    " + u + "/overlay")
	fmt.Println("  초록 배경    " + u + "/overlay?bg=green")
	fmt.Println()
	go a.launch(u, os.Getenv("SOCCERCAST_NOBROWSER") == "", hot.Win)
	if err := a.serve(ln); err != nil {
		fatal(err.Error())
	}
}

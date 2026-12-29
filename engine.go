package main

import (
	"fmt"
	"hash/fnv"
	"html"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------- 데이터 모델 ----------

type Player struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Orig string `json:"orig"` // API 원래 이름 (한글로 바꿔도 보존)
	Num  int    `json:"num"`
	Pos  string `json:"pos"`
	Row  int    `json:"row"` // 1 = 골키퍼 줄
	Col  int    `json:"col"`
}

type Team struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	Short     string   `json:"short"`
	Orig      string   `json:"orig"`
	Color     string   `json:"color"`
	Logo      string   `json:"logo"`
	Formation string   `json:"formation"`
	Coach     string   `json:"coach"`
	XI        []Player `json:"xi"`
	Bench     []Player `json:"bench"`
	Kit       *Kit     `json:"kit,omitempty"`      // 지금 입힌 유니폼. 없으면 팀 색으로 그린다
	KitSel    string   `json:"kitSel,omitempty"`   // 고른 방식: auto, home, away, third, custom, none
	KitVar    string   `json:"kitVar,omitempty"`   // 자동으로 정해진 것: home, away, third
	KitHow    string   `json:"kitHow,omitempty"`   // data: 데이터의 색으로, guess: 예상으로
	KitTeam   string   `json:"kitTeam,omitempty"`  // 유니폼을 가져온 팀
	KitRaw    *Kit     `json:"kitRaw,omitempty"`   // 라인업 데이터에 들어 있던 색
	OwnColor  bool     `json:"ownColor,omitempty"` // 팀 색을 직접 골랐다
	Base      string   `json:"base,omitempty"`     // 유니폼에 맞추기 전의 팀 색
}

// Kind: goal, pen, own, penmiss, yellow, red, sub, var
type Event struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Side   int    `json:"side"`
	Min    int    `json:"min"`
	Extra  int    `json:"extra"`
	PID    int    `json:"pid"`
	Player string `json:"player"`
	AID    int    `json:"aid"` // 골: 도움, 교체: 들어온 선수
	Assist string `json:"assist"`
	Note   string `json:"note"`
	Manual bool   `json:"manual"`
	Filled bool   `json:"filled,omitempty"` // 득점자를 데이터가 채웠다
	At     int64  `json:"at"`               // 직접 또는 화면으로 기록한 시각
}

type Clock struct {
	Running bool  `json:"running"`
	BaseMs  int64 `json:"baseMs"`
	Anchor  int64 `json:"anchor"` // unix ms
	Added   int   `json:"added"`  // 표시할 추가시간(분)
	Touched bool  `json:"touched"`
}

type Match struct {
	Mode      string  `json:"mode"` // manual, api, demo, replay
	FixtureID int     `json:"fixtureId"`
	League    string  `json:"league"`
	Kickoff   int64   `json:"kickoff"`
	Plan      string  `json:"plan,omitempty"` // 일정에서 고른 경기. 데이터가 열리면 연결한다
	Status    string  `json:"status"`         // NS 1H HT 2H BT ET1 ET2 P FT INT PST CANC
	Teams     [2]Team `json:"teams"`
	Auto      [2]int  `json:"auto"`
	Offset    [2]int  `json:"offset"`
	Pen       [2]int  `json:"pen"`
	HasPen    bool    `json:"hasPen"`
	PenManual bool    `json:"penManual"`
	Clock     Clock   `json:"clock"`
	Rate      int     `json:"rate"` // 시계 배속 (연습 경기에서만 1보다 큼)
	Events    []Event `json:"events"`

	// 내부 동기화 상태
	Synced     bool              `json:"synced"`
	APIStatus  string            `json:"apiStatus"`
	Pending    [2]int            `json:"pending"` // 알림은 나갔지만 득점자를 아직 모르는 골
	Skip       [2]int            `json:"skip"`    // 직접 입력으로 득점자까지 이미 알린 골
	Notified   map[string]bool   `json:"notified"`
	Hidden     map[string]bool   `json:"hidden"` // 사용자가 지운 자동 기록
	LineupEdit [2]bool           `json:"lineupEdit"`
	Screen     ScreenState       `json:"screen"`
	ScreenAt   int64             `json:"screenAt"`       // 화면에서 점수를 마지막으로 읽은 시각
	ByScreen   bool              `json:"byScreen"`       // 지난 갱신 때 점수를 화면이 맡고 있었다
	Link       map[string]string `json:"link,omitempty"` // 데이터의 골 기록 → 우리가 먼저 기록한 같은 골
	DropAt     [2]int64          `json:"dropAt"`         // 데이터의 점수가 줄어든 것을 처음 본 시각
	Quiet      bool              `json:"quiet"`          // 다음 갱신은 알림 없이 맞춘다
	Replay     *ReplayState      `json:"replay,omitempty"`
}

type View struct {
	Scene     string `json:"scene"`  // side, pred, bug, board, lineup, off
	Lineup    string `json:"lineup"` // both, home, away
	Cam       bool   `json:"cam"`
	ClockMode string `json:"clockMode"` // full, min
	Alerts    bool   `json:"alerts"`
	GoalSec   int    `json:"goalSec"`
	CardSec   int    `json:"cardSec"`
	Right     bool   `json:"right"`   // 세로 라인업을 오른쪽에
	HideBug   bool   `json:"hideBug"` // 세로 라인업에서 점수판 숨김
	HideLogo  bool   `json:"hideLogo"`
	SmallGoal bool   `json:"smallGoal"`      // 이전 버전의 설정
	GoalFx    string `json:"goalFx"`         // 골 연출: cast(중계 느낌), big(화면 전체), small(아래 띠만)
	Flip      bool   `json:"flip"`           // 선수 좌우 뒤집기
	SideTeam  string `json:"sideTeam"`       // 옆 라인업에 보일 팀: auto(번갈아), home, away, both
	Wide      bool   `json:"wide,omitempty"` // 한 경기장에 두 팀을 가로로 눕힌다
	Style     string `json:"style"`          // 라인업 모양: 유니폼 shirt(기본), night(야간 경기장), vivid(팀 컬러), white(화이트), locker(라커룸), sticker(스티커), 그 밖에 list(명단), card(선수 카드), chalk(전술판), neon(네온), clear(투명), band(사선 띠)
	// 색. 비어 있으면 기본색
	Bg         string `json:"bg"`                   // 프로그램 배경
	Accent     string `json:"accent"`               // 프로그램의 고른 메뉴와 주요 버튼
	Plate      string `json:"plate"`                // 방송 화면의 밝은 칸
	Dark       string `json:"dark"`                 // 방송 화면의 진한 칸
	Tab        string `json:"tab,omitempty"`        // 둥근 점수판의 시계 칸
	Grass      string `json:"grass"`                // 직접 고른 라인업 배경색
	Pitch      string `json:"pitch,omitempty"`      // 라인업 배경: auto(챔피언스리그만 파랑), green, cl, custom(Grass). 빈 값은 Grass가 있으면 custom, 없으면 auto
	ScorerPop  bool   `json:"scorerPop,omitempty"`  // 골 알림이 사라진 뒤에 알게 된 득점자를 따로 한 번 더 알린다
	BugStyle   string `json:"bugStyle,omitempty"`   // 점수판 모양: 빈 값(둥근 띠), flat(각진 띠)
	BugColor   string `json:"bugColor,omitempty"`   // 점수판 색: 빈 값(챔피언스리그만 한 가지 색), team(팀 색), one(한 가지 색)
	BugLogo    bool   `json:"bugLogo,omitempty"`    // 점수판 양쪽 끝에 팀 로고를 넣는다
	NoCrest    bool   `json:"noCrest,omitempty"`    // 골 알림에 팀 로고를 넣지 않는다
	ClockSide  bool   `json:"clockSide,omitempty"`  // 시계를 점수판 아래가 아니라 왼쪽에 둔다
	NoKitColor bool   `json:"noKitColor,omitempty"` // 팀 색을 유니폼에 맞추지 않는다
	NoTheme    bool   `json:"noTheme,omitempty"`    // 챔피언스리그 경기에도 기본색을 쓴다

	// 퍼센트. 0은 처음 크기(100)
	LineSize int `json:"lineSize,omitempty"` // 옆 라인업 전체
	KitSize  int `json:"kitSize,omitempty"`  // 유니폼
	NameSize int `json:"nameSize,omitempty"` // 선수 이름
	Lit      int `json:"lit,omitempty"`      // 경기장 밝기

	Spot map[string]Spot `json:"spot,omitempty"` // 화면마다 직접 옮긴 점수판과 시계 자리
}

// 점수판과 시계 자리. 없으면 처음 자리다. 시계만 없으면 점수판에 붙어 다닌다
type Spot struct {
	Bug *Pos `json:"bug,omitempty"`
	Clk *Pos `json:"clk,omitempty"`
}

// 1920x1080 화면에서의 자리. 팀 이름이 길어져도 맞춰 둔 쪽이 움직이지 않게 왼쪽(l), 가운데(c), 오른쪽(r) 가운데 하나를 기준으로 잡는다
type Pos struct {
	A string `json:"a"`
	X int    `json:"x"`
	Y int    `json:"y"`
}

type Feed struct {
	State     string `json:"state"` // off, ok, wait, error, done
	Message   string `json:"message"`
	LastOK    int64  `json:"lastOk"`
	Next      int64  `json:"next"`
	Remaining int    `json:"remaining"`
	Limit     int    `json:"limit"`
	Interval  int    `json:"interval"`
	HasKey    bool   `json:"hasKey"`
	KeyState  string `json:"keyState"` // ok, bad, quota, net, 빈 값은 확인 전
	KeyPlan   string `json:"keyPlan"`
	KeyAt     int64  `json:"keyAt"`
	Speed     int    `json:"speed"`
	Source    string `json:"source"` // screen, data
	Level     string `json:"level"`  // 데이터로 받을 것: lineup, scorer, all
}

type Alert struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"` // goal, scorer, cancel, yellow, red, sub, penmiss, var
	Side   int    `json:"side"`
	Event  *Event `json:"event,omitempty"`
	Score  [2]int `json:"score"`
	Text   string `json:"text"`
	MinTxt string `json:"minTxt"`
	Count  int    `json:"count,omitempty"`
}

type Engine struct {
	mu  sync.Mutex
	M   Match
	V   View
	F   Feed
	P   Predictions
	seq int64

	clkSeen int64                     // 화면에서 흐르는 시계를 마지막으로 읽은 시각
	holdAt  int64                     // 데이터가 먼저 알린 종료를 미루기 시작한 시각. 0이면 미루는 중이 아니다
	brk     struct{ from, to string } // 데이터가 끝낸 전후반. 화면의 시계가 계속 가면 되돌린다

	notify func(kind string, payload any)
}

func newMatch() Match {
	m := Match{Mode: "manual", Status: "NS", Notified: map[string]bool{}, Hidden: map[string]bool{}, Events: []Event{}}
	m.Teams[0] = Team{Name: "홈팀", Short: "홈", Color: "#1D3FBB", XI: []Player{}, Bench: []Player{}}
	m.Teams[1] = Team{Name: "원정팀", Short: "원정", Color: "#C4262E", XI: []Player{}, Bench: []Player{}}
	return m
}

func newEngine(notify func(string, any)) *Engine {
	return &Engine{M: newMatch(), notify: notify,
		V: defaultView()}
}

// 대회의 색. 챔피언스리그만 따로 있다
func (e *Engine) theme() string {
	if !e.V.NoTheme && e.M.League == leagueDict[2] {
		return "cl"
	}
	return ""
}

func nowMs() int64 { return time.Now().UnixMilli() }

func (e *Engine) score(s int) int {
	v := e.M.Auto[s] + e.M.Offset[s]
	if v < 0 {
		v = 0
	}
	return v
}
func (e *Engine) scores() [2]int { return [2]int{e.score(0), e.score(1)} }

// ---------- 시계 ----------

var rank = map[string]int{"NS": 0, "1H": 1, "HT": 2, "2H": 3, "BT": 4, "ET1": 5, "ET2": 6, "P": 7, "FT": 8}

func periodBase(st string) (startMin, capMin int) {
	switch st {
	case "1H":
		return 0, 45
	case "2H":
		return 45, 90
	case "ET1":
		return 90, 105
	case "ET2":
		return 105, 120
	}
	return 0, 0
}

func (e *Engine) elapsedMs() int64 {
	c := e.M.Clock
	v := c.BaseMs
	if c.Running {
		v += (nowMs() - c.Anchor) * int64(max(1, e.M.Rate))
	}
	if v < 0 {
		v = 0
	}
	return v
}

func (e *Engine) setClock(ms int64, running bool) {
	if ms < 0 {
		ms = 0
	}
	e.M.Clock.BaseMs = ms
	e.M.Clock.Anchor = nowMs()
	e.M.Clock.Running = running
}

// 현재 경기 분 (기록용): 23, 45+2 형태
func (e *Engine) minute() (int, int) {
	start, capm := periodBase(e.M.Status)
	min := int(e.elapsedMs()/60000) + 1
	switch e.M.Status {
	case "NS":
		return 0, 0
	case "HT":
		return 45, 0
	case "BT", "P", "FT":
		return int(e.elapsedMs() / 60000), 0
	}
	if capm > 0 && min > capm {
		return capm, min - capm
	}
	if min <= start {
		min = start + 1
	}
	return min, 0
}

func minText(m, x int) string {
	if m <= 0 {
		return ""
	}
	if x > 0 {
		return fmt.Sprintf("%d+%d'", m, x)
	}
	return fmt.Sprintf("%d'", m)
}

func (e *Engine) setStatus(st string) {
	if st == e.M.Status {
		return
	}
	prev := e.M.Status
	e.M.Status, e.brk.from = st, ""
	start, capm := periodBase(st)
	if capm > 0 {
		if pr, ok := rank[prev]; prev == "INT" || ok && pr > rank[st] { // 재개하거나 되돌릴 때는 시간을 이어 간다
			e.setClock(max(e.elapsedMs(), int64(start)*60000), true)
		} else {
			e.setClock(int64(start)*60000, true)
			e.M.Clock.Added = 0
			e.M.Clock.Touched = false
		}
		return
	}
	switch st {
	case "NS":
		e.setClock(0, false)
	default:
		e.setClock(e.elapsedMs(), false)
	}
	if st == "P" {
		e.M.HasPen = true
	}
	e.M.Clock.Added = 0
}

// ---------- 알림 ----------

func (e *Engine) alert(kind string, side int, ev *Event, text string) {
	if !e.V.Alerts {
		return
	}
	e.replayAlert(kind, side, ev)
	e.seq++
	a := Alert{ID: nowMs()*100 + e.seq%100, Kind: kind, Side: side, Score: e.scores(), Text: text}
	if ev != nil {
		c := *ev
		a.Event = &c
		a.MinTxt = minText(ev.Min, ev.Extra)
	} else if m, x := e.minute(); m > 0 {
		a.MinTxt = minText(m, x)
	}
	e.notify("alert", a)
}

func isGoal(k string) bool { return k == "goal" || k == "pen" || k == "own" }

// ---------- 직접 조작 ----------

func (e *Engine) findPlayer(side, pid int) *Player {
	if pid == 0 {
		return nil
	}
	t := &e.M.Teams[side]
	for i := range t.XI {
		if t.XI[i].ID == pid {
			return &t.XI[i]
		}
	}
	for i := range t.Bench {
		if t.Bench[i].ID == pid {
			return &t.Bench[i]
		}
	}
	return nil
}

func (e *Engine) manualEvent(ev Event, silent bool) {
	ev.Manual, ev.At = true, nowMs()
	e.seq++
	ev.Key = fmt.Sprintf("m%d-%d", nowMs(), e.seq)
	if ev.Min == 0 {
		ev.Min, ev.Extra = e.minute()
	}
	if p := e.findPlayer(e.playerSide(ev), ev.PID); p != nil && ev.Player == "" {
		ev.Player = p.Name
	}
	if p := e.findPlayer(e.playerSide(ev), ev.AID); p != nil && ev.Assist == "" {
		ev.Assist = p.Name
	}
	if isGoal(ev.Kind) {
		e.M.Offset[ev.Side]++
	}
	e.M.Events = append(e.M.Events, ev)
	e.sortEvents()
	if silent {
		return
	}
	kind := ev.Kind
	if isGoal(kind) {
		kind = "goal"
	}
	e.alert(kind, ev.Side, &ev, "")
}

// 자책골은 득점 팀의 상대 선수가 넣은 것
// 기록에 적힌 선수를 명단과 잇는다. 데이터의 기록과 명단이 같은 선수를 다른 번호로 적거나 번호를 빠뜨리기도 한다.
// 이어 두지 않으면 교체가 라인업에 나오지 않고, 명단에서 고친 이름도 기록에 전달되지 않는다
func (e *Engine) seat(s *Snapshot, names *Names) {
	evs := append([]Event{}, s.Events...)
	for i := range evs {
		ev := &evs[i]
		side := e.playerSide(*ev)
		t := &e.M.Teams[side]
		if len(t.XI) == 0 {
			continue
		}
		link := func(id *int, name string) bool {
			if name == "" || e.findPlayer(side, *id) != nil {
				return true
			}
			hit := 0
			for _, l := range [][]Player{t.XI, t.Bench} {
				for _, p := range l {
					if samePlayer(p.Orig, name) {
						if hit != 0 && hit != p.ID {
							return false // 비슷한 이름이 둘이면 정하지 않는다
						}
						hit = p.ID
					}
				}
			}
			if hit != 0 {
				*id = hit
			}
			return hit != 0
		}
		link(&ev.PID, ev.Player)
		if ev.Kind == "sub" && !link(&ev.AID, ev.Assist) { // 후보 명단에 없는 선수가 들어왔다
			if ev.AID == 0 {
				h := fnv.New32a()
				h.Write([]byte(ev.Assist))
				ev.AID = 1_500_000_000 + int(h.Sum32()%400_000_000)
			}
			if e.findPlayer(side, ev.AID) == nil {
				t.Bench = append(t.Bench, Player{ID: ev.AID, Orig: ev.Assist, Name: names.playerIn(t.Orig, ev.AID, ev.Assist)})
			}
		} else if ev.Kind != "sub" {
			link(&ev.AID, ev.Assist)
		}
	}
	s.Events = evs
}

// "N. O'Reilly" 와 "Nico O'Reilly" 를 같은 선수로 본다
func samePlayer(a, b string) bool {
	f := func(s string) []string {
		return strings.Fields(bare(foldMap.Replace(strings.ToLower(html.UnescapeString(s)))))
	}
	x, y := f(a), f(b)
	if len(x) == 0 || len(y) == 0 {
		return false
	}
	if strings.Join(x, " ") == strings.Join(y, " ") {
		return true
	}
	return len(x) > 1 && len(y) > 1 && x[len(x)-1] == y[len(y)-1] && x[0][:1] == y[0][:1] && (len(x[0]) == 1 || len(y[0]) == 1 || x[0] == y[0])
}

func (e *Engine) playerSide(ev Event) int {
	if ev.Kind == "own" {
		return 1 - ev.Side
	}
	return ev.Side
}

func (e *Engine) deleteEvent(key string) {
	for i, ev := range e.M.Events {
		if ev.Key != key {
			continue
		}
		e.M.Events = append(e.M.Events[:i], e.M.Events[i+1:]...)
		if isGoal(ev.Kind) {
			e.M.Offset[ev.Side]--
		}
		if !ev.Manual {
			e.M.Hidden[key] = true
		} else if d := e.linkOf(key); d != "" {
			e.M.Hidden[d] = true
			delete(e.M.Link, d)
		}
		return
	}
}

func (e *Engine) sortEvents() {
	sort.SliceStable(e.M.Events, func(i, j int) bool {
		a, b := e.M.Events[i], e.M.Events[j]
		if a.Min != b.Min {
			return a.Min < b.Min
		}
		return a.Extra < b.Extra
	})
}

// ---------- 자동 데이터 반영 ----------

// Snapshot 은 API 응답을 정리한 것. Events 의 Side 는 득점/행위 팀 기준.
type Snapshot struct {
	FixtureID int
	League    string
	Kickoff   int64
	Status    string
	Elapsed   int
	Extra     int
	Score     [2]int
	Pen       [2]int
	HasPen    bool
	Teams     [2]Team
	HasLineup bool
	Events    []Event
}

// level 이 all 이 아니면 처음 한 번만 점수와 시간을 맞추고, 그 뒤로는 라인업(과 득점자)만 갱신한다.
func (e *Engine) apply(s Snapshot, names *Names, level string) {
	first := !e.M.Synced
	m := &e.M
	if m.Quiet {
		defer func(v bool) { e.V.Alerts, m.Quiet = v, false }(e.V.Alerts)
		e.V.Alerts = false
	}

	// 팀과 라인업
	m.League, m.Kickoff = s.League, s.Kickoff
	for i := range s.Teams {
		t := &m.Teams[i]
		n := s.Teams[i]
		if t.ID != n.ID {
			t.Kit, t.KitSel, t.KitVar, t.KitHow, t.KitTeam, t.KitRaw, t.Base, t.OwnColor = nil, "", "", "", "", nil, "", false
		}
		if n.Kit != nil {
			t.KitRaw = n.Kit
		} else if len(n.XI) > 0 && n.Color != "" {
			t.KitRaw = &Kit{Body: n.Color}
		}
		if first || t.ID != n.ID {
			t.Base = ""
			nt := names.team(n.ID, n.Orig)
			t.ID, t.Orig, t.Name, t.Short = n.ID, n.Orig, nt.Name, nt.Short
			t.Color = nt.Color
			if t.Color == "" {
				t.Color = [2]string{"#1D3FBB", "#C4262E"}[i]
			}
		}
		t.Logo = n.Logo
		if len(n.XI) > 0 && !m.LineupEdit[i] {
			if (first || len(t.XI) == 0) && t.Base == "" && n.Color != "" && names.team(n.ID, n.Orig).Color == "" {
				t.Color = n.Color
			}
			t.Formation, t.Coach = n.Formation, n.Coach
			if v, ok := koreanIn(n.Orig, n.Coach); ok {
				t.Coach = v
			}
			t.XI, t.Bench = localize(n.Orig, n.XI, names), localize(n.Orig, n.Bench, names)
		}
	}
	e.autoKits(names)
	if len(s.Teams[0].XI) > 0 && len(s.Teams[1].XI) > 0 && (m.Teams[1].Kit == nil || e.V.NoKitColor) && tooClose(m.Teams[0].Color, m.Teams[1].Color) {
		m.Teams[1].Color = alternate(m.Teams[0].Color)
	}

	e.seat(&s, names)

	if level != "all" && !first {
		if level == "scorer" {
			e.fillScorers(s, names)
		}
		return
	}

	// 경기 상태: API 값이 바뀌었을 때만 따라가고, 사용자가 먼저 넘긴 상태는 되돌리지 않는다
	if s.Status == m.APIStatus {
		e.holdAt = 0
	}
	if first || s.Status != m.APIStatus && !e.holdStatus(s.Status) {
		m.APIStatus = s.Status
		_, known := rank[m.Status]
		nr, nk := rank[s.Status]
		if first || !known || !nk || nr > rank[m.Status] {
			from := m.Status
			if first {
				from, m.Status = "", "" // 반드시 새로 설정
			}
			e.setStatus(s.Status)
			if _, c := periodBase(from); c > 0 {
				e.brk.from, e.brk.to = from, s.Status
			}
		}
	}
	e.syncClock(s, first)

	// 점수
	fresh := [2]int{}
	// 화면으로 점수를 읽는 동안에는 데이터가 점수를 바꾸지 않는다. 데이터는 늦거나 잠깐 되돌아가기도 해서,
	// 뒤늦게 확인된 골이 한 번 더 올라갈 수 있다
	live := !first && e.screenLive()
	if live {
		for i := range m.Auto {
			m.Offset[i] += m.Auto[i] - s.Score[i]
			m.Auto[i] = s.Score[i]
		}
		m.Pending, m.Skip, m.DropAt = [2]int{}, [2]int{}, [2]int64{}
	} else if first {
		m.Auto, m.Offset, m.Pending, m.Skip = s.Score, [2]int{}, [2]int{}, [2]int{}
	} else {
		for i := 0; i < 2; i++ {
			if m.ByScreen && m.Offset[i] < 0 { // 화면이 끊긴 사이 데이터에 먼저 들어온 골
				fresh[i] -= m.Offset[i]
				m.Offset[i] = 0
			}
			d := s.Score[i] - m.Auto[i]
			if d >= 0 {
				m.DropAt[i] = 0
			} else if m.Mode == "api" && m.Offset[i] >= 0 { // 잠깐 되돌아간 것일 수 있으니 이어질 때만 취소로 본다
				if m.DropAt[i] == 0 {
					m.DropAt[i] = nowMs()
				}
				if nowMs()-m.DropAt[i] < dropHold {
					continue
				}
				m.DropAt[i] = 0
			}
			m.Auto[i] = s.Score[i]
			for ; d > 0; d-- {
				if m.Offset[i] > 0 { // 직접 먼저 올린 골을 API가 뒤따라 확인
					m.Offset[i]--
					switch e.confirmManualGoal(i) {
					case "known":
						m.Skip[i]++
					case "":
						m.Pending[i]++
					}
				} else {
					fresh[i]++
				}
			}
			for ; d < 0; d++ {
				if m.Offset[i] < 0 {
					m.Offset[i]++
				} else {
					if m.Pending[i] > 0 {
						m.Pending[i]--
					}
					e.alert("cancel", i, nil, "")
				}
			}
		}
	}
	if !m.PenManual {
		m.Pen, m.HasPen = s.Pen, s.HasPen || m.Status == "P"
	}

	// 이벤트
	m.ByScreen = live
	present := map[string]bool{}
	merged := []Event{}
	have := map[string]bool{}
	for _, ev := range m.Events {
		have[ev.Key] = true
	}
	for _, ev := range s.Events {
		present[ev.Key] = true
		if isGoal(ev.Kind) {
			if k := m.Link[ev.Key]; k != "" && have[k] { // 우리가 먼저 기록해 둔 골이다
				continue
			}
			if live && !have[ev.Key] {
				continue
			}
		}
		tm := m.Teams[e.playerSide(ev)].Orig
		ev.Player = names.playerIn(tm, ev.PID, ev.Player)
		ev.Assist = names.playerIn(tm, ev.AID, ev.Assist)
		if p := e.findPlayer(e.playerSide(ev), ev.PID); p != nil {
			ev.Player = p.Name
		}
		if p := e.findPlayer(e.playerSide(ev), ev.AID); p != nil {
			ev.Assist = p.Name
		}
		seen := m.Notified[ev.Key]
		if first {
			m.Notified[ev.Key] = true
		} else if !seen {
			e.announce(ev, &fresh)
		}
		if !m.Hidden[ev.Key] {
			merged = append(merged, ev)
		}
	}
	// 골 기록이 취소되면 같은 선수의 다음 골을 다시 알릴 수 있게 정리
	for k := range m.Notified {
		if !present[k] && !live && (strings.HasPrefix(k, "goal|") || strings.HasPrefix(k, "pen|") || strings.HasPrefix(k, "own|")) {
			delete(m.Notified, k)
			delete(m.Hidden, k)
		}
	}
	for _, ev := range m.Events {
		if ev.Manual || !present[ev.Key] && isGoal(ev.Kind) && (live || m.DropAt[ev.Side] != 0) {
			merged = append(merged, ev)
		}
	}
	m.Events = merged
	e.sortEvents()
	if live {
		e.fillScorers(s, names)
	}

	// 득점자 정보 없이 점수만 먼저 온 골
	for i := 0; i < 2; i++ {
		for ; fresh[i] > 0; fresh[i]-- {
			m.Pending[i]++
			e.alert("goal", i, nil, "")
		}
	}
	m.Synced = true
}

const dropHold = 30_000

// 화면에서 점수를 읽고 있다. 리플레이로 점수판이 잠깐 사라지는 동안도 읽는 중으로 본다
func (e *Engine) screenLive() bool {
	return e.M.Mode == "api" && nowMs()-e.M.ScreenAt < 150_000
}

// 데이터가 같은 골을 확인했으므로 직접 입력한 기록은 치운다.
// 득점자까지 알린 골이면 known, 이미 데이터의 기록과 짝을 지은 골이면 linked
func (e *Engine) confirmManualGoal(side int) string {
	res := ""
	for i, ev := range e.M.Events {
		if !ev.Manual || !isGoal(ev.Kind) || ev.Side != side {
			continue
		}
		if e.linkOf(ev.Key) != "" {
			res = "linked"
			continue
		}
		e.M.Events = append(e.M.Events[:i:i], e.M.Events[i+1:]...)
		if ev.Player != "" {
			return "known"
		}
		return ""
	}
	return res
}

func (e *Engine) linkOf(key string) string {
	for d, k := range e.M.Link {
		if k == key {
			return d
		}
	}
	return ""
}

func (e *Engine) link(data, key string) {
	if e.M.Link == nil {
		e.M.Link = map[string]string{}
	}
	if old := e.linkOf(key); old != "" {
		delete(e.M.Link, old)
	}
	e.M.Link[data], e.M.Notified[data] = key, true
}

func (e *Engine) announce(ev Event, fresh *[2]int) {
	m := &e.M
	if isGoal(ev.Kind) {
		i := ev.Side
		switch {
		case fresh[i] > 0:
			fresh[i]--
			m.Notified[ev.Key] = true
			e.alert("goal", i, &ev, "")
		case m.Skip[i] > 0:
			m.Skip[i]--
			m.Notified[ev.Key] = true
		case m.Pending[i] > 0:
			if ev.Player == "" {
				return
			}
			m.Pending[i]--
			m.Notified[ev.Key] = true
			e.alert("scorer", i, &ev, "")
		}
		// 점수보다 기록이 먼저 왔으면 점수가 오를 때까지 기다린다
		return
	}
	// 선수 이름이 비어 있으면 다음 갱신까지 기다린다
	if ev.Kind != "var" && ev.Player == "" {
		return
	}
	m.Notified[ev.Key] = true
	// 직접 먼저 알린 카드·교체와 같은 기록이면 알림을 다시 내지 않는다
	for i, x := range m.Events {
		if x.Manual && x.Kind == ev.Kind && x.Side == ev.Side &&
			(x.Player == "" || x.PID == ev.PID && x.PID != 0 || x.Player == ev.Player) && abs(x.Min-ev.Min) <= 6 {
			m.Events = append(m.Events[:i:i], m.Events[i+1:]...)
			return
		}
	}
	e.alert(ev.Kind, ev.Side, &ev, ev.Note)
}

func (e *Engine) syncClock(s Snapshot, first bool) {
	_, capm := periodBase(e.M.Status)
	if capm == 0 || s.Elapsed <= 0 || s.Status != e.M.Status {
		if first && s.Elapsed > 0 {
			e.setClock(int64(s.Elapsed)*60000, false)
		}
		return
	}
	cur := e.elapsedMs()
	total := s.Elapsed + s.Extra
	target := int64(total-1)*60000 + 30000
	if s.Elapsed >= capm && s.Extra == 0 {
		// 추가시간 정보가 없으면 정규시간이 끝났다는 것만 확실하다
		if cur < int64(capm-1)*60000 {
			e.setClock(int64(capm)*60000, true)
		}
		return
	}
	tol := int64(75000)
	if e.M.Clock.Touched {
		tol = 240000
	}
	d := cur - target
	if first || d > tol || d < -tol {
		e.setClock(target, true)
		e.M.Clock.Touched = false
	}
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

func localize(team string, ps []Player, n *Names) []Player {
	out := make([]Player, len(ps))
	for i, p := range ps {
		p.Orig = p.Name
		p.Name = n.playerIn(team, p.ID, p.Name)
		out[i] = p
	}
	return out
}

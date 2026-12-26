package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// 다시보기 시험: 이미 끝난 경기의 기록을 화면 시계에 맞춰 조금씩 공개해서 생방송처럼 굴린다.
// 골은 실제와 똑같이 중계 창에서 읽고, 읽은 결과를 기록과 견줘 채점한다.

const builtinReplay = 2

type ReplayGoal struct {
	Min   int    `json:"min"`
	Extra int    `json:"extra"`
	Side  int    `json:"side"`
	Name  string `json:"name"`
	Key   string `json:"key"`
	Score [2]int `json:"score"` // 골이 들어간 뒤 점수
	Pre   int    `json:"pre"`   // 이 골을 보려면 여기서부터 (초)
	Read  string `json:"read"`  // 화면에서 읽은 순간의 경기 시계
	Named bool   `json:"named"`
	Miss  bool   `json:"miss"`
}

type ReplayState struct {
	Goals  []ReplayGoal `json:"goals"`
	Seek   bool         `json:"seek"`   // 사용자가 다시보기 위치를 옮기는 중
	Target int          `json:"target"` // 옮길 위치 (초)
	Want   [2]int       `json:"want"`   // 그 위치에서 보여야 할 점수
	From   int          `json:"from"`   // 마지막으로 건너뛴 위치의 순서값
	Wrong  []string     `json:"wrong"`  // 기록에 없는 점수
	Cards  int          `json:"cards"`
	Subs   int          `json:"subs"`
	Last   int64        `json:"last"` // 직전 확인 때의 경기 시계 (ms)
	Peak   int64        `json:"peak"` // 기록을 공개한 데까지의 시계
	PeakSt string       `json:"peakSt"`
}

func minPeriod(m int) string {
	switch {
	case m <= 45:
		return "1H"
	case m <= 90:
		return "2H"
	case m <= 105:
		return "ET1"
	}
	return "ET2"
}

// 전후반을 합쳐 앞뒤를 비교하는 값
func order(st string, sec int) int { return rank[st]*10000 + sec }

func mmss(sec int) string { return fmt.Sprintf("%02d:%02d", sec/60, sec%60) }

// 데이터는 실제로도 늦게 오므로, 화면 시계가 그 분을 다 지나고 20초 뒤에 공개한다. 화면보다 먼저 나오지 않는다.
// 시계를 조금 되맞춰도 이미 공개한 기록은 거두지 않도록 기록은 seen 까지 공개한다.
func replayAt(full Snapshot, st string, ms, seen int64) Snapshot {
	s := full
	s.Status, s.Elapsed, s.Extra, s.Score, s.Events, s.HasPen, s.Pen = st, 0, 0, [2]int{}, []Event{}, false, [2]int{}
	if start, capm := periodBase(st); capm > 0 {
		s.Elapsed = max(int(ms/60000)+1, start+1)
		if s.Elapsed > capm {
			s.Elapsed, s.Extra = capm, s.Elapsed-capm
		}
	} else if st != "NS" {
		s.Elapsed = int(ms / 60000)
	}
	for _, ev := range full.Events {
		if p := minPeriod(ev.Min); rank[st] < rank[p] || st == p && seen < int64(ev.Min+ev.Extra)*60000+20000 {
			continue
		}
		s.Events = append(s.Events, ev)
		if isGoal(ev.Kind) {
			s.Score[ev.Side]++
		}
	}
	if st == "FT" {
		s.HasPen, s.Pen = full.HasPen, full.Pen
	}
	return s
}

func (e *Engine) replayGoals(full Snapshot, names *Names) []ReplayGoal {
	out, sc := []ReplayGoal{}, [2]int{}
	for _, ev := range full.Events {
		if !isGoal(ev.Kind) {
			continue
		}
		sc[ev.Side]++
		start, _ := periodBase(minPeriod(ev.Min))
		g := ReplayGoal{Min: ev.Min, Extra: ev.Extra, Side: ev.Side, Name: names.player(ev.PID, ev.Player), Key: ev.Key, Score: sc}
		// 기록 사이트마다 1분쯤 차이가 나므로 넉넉히 앞에서 시작한다
		g.Pre = max((ev.Min+ev.Extra-1)*60-90, start*60)
		out = append(out, g)
	}
	return out
}

func (e *Engine) replayMark() string {
	m := e.M
	if m.Replay != nil {
		r := *m.Replay
		r.Last, r.Peak = 0, 0
		m.Replay = &r
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func (e *Engine) replayTick(full Snapshot, names *Names, level string) {
	m := &e.M
	if m.Replay == nil {
		m.Replay = &ReplayState{Goals: e.replayGoals(full, names), Wrong: []string{}}
	}
	r := m.Replay
	ms := e.elapsedMs()
	if d := ms - r.Last; m.Synced && (d > 90_000 || d < -90_000) {
		m.Quiet = true // 다시보기를 건너뛰었다. 지나간 기록은 알림 없이 맞춘다
	}
	r.Last = ms
	if m.Status != r.PeakSt || ms < r.Peak-90_000 {
		r.PeakSt, r.Peak = m.Status, ms
	}
	r.Peak = max(r.Peak, ms)
	e.apply(replayAt(full, m.Status, ms, r.Peak), names, level)
	if r.Seek || !m.Screen.Has {
		return
	}
	for i := range r.Goals {
		g := &r.Goals[i]
		at := order(minPeriod(g.Min), (g.Min+g.Extra)*60)
		if g.Read == "" && at > r.From && order(m.Status, int(ms/1000)) > at+120 {
			g.Miss = true
		}
	}
}

// 다시보기 위치를 옮긴다. 그 시점까지의 점수와 기록을 알림 없이 맞추고, 화면이 따라올 때까지 기다린다.
func (e *Engine) replaySeek(full Snapshot, names *Names, sec int, st string) {
	m := &e.M
	r := m.Replay
	keep := m.Teams
	m.Events, m.Auto, m.Offset, m.Pending, m.Skip = []Event{}, [2]int{}, [2]int{}, [2]int{}, [2]int{}
	m.Notified, m.Hidden, m.Synced, m.Quiet = map[string]bool{}, map[string]bool{}, false, true
	m.Pen, m.HasPen, m.PenManual = [2]int{}, false, false
	s := replayAt(full, st, int64(sec)*1000, int64(sec)*1000)
	e.apply(s, names, "all")
	for i := range m.Teams {
		if m.Teams[i].ID == keep[i].ID && keep[i].Name != "" {
			m.Teams[i].Name, m.Teams[i].Short, m.Teams[i].Color, m.Teams[i].Base = keep[i].Name, keep[i].Short, keep[i].Color, keep[i].Base
		}
	}
	e.setClock(int64(sec)*1000, false)
	m.Clock.Added = 0
	m.Screen = ScreenState{}
	r.Seek, r.Target, r.Want, r.From, r.Last, r.PeakSt, r.Peak = true, sec, s.Score, order(st, sec), int64(sec)*1000, st, int64(sec)*1000
	for i := range r.Goals { // 다시 시험할 골은 채점을 지운다
		if g := &r.Goals[i]; order(minPeriod(g.Min), (g.Min+g.Extra)*60) > r.From {
			g.Read, g.Named, g.Miss = "", false, false
		}
	}
}

func (e *Engine) replayReady() {
	r := e.M.Replay
	r.Seek = false
	e.M.Screen = ScreenState{true, r.Want}
	if _, capm := periodBase(e.M.Status); capm > 0 && !e.M.Clock.Running {
		e.setClock(e.elapsedMs(), true)
	}
	r.Last = e.elapsedMs()
}

// 화면 점수가 들어왔을 때. true면 평소 처리를 하지 않는다.
func (e *Engine) replayScreen(now [2]int) bool {
	r := e.M.Replay
	if r == nil {
		return false
	}
	if r.Seek { // 화면 시계까지 맞으면 replayClock 이, 시계를 안 읽으면 사용자가 끝낸다
		e.M.Screen = ScreenState{true, now}
		return true
	}
	prev := e.M.Screen
	if !prev.Has || prev.Score == now {
		return false
	}
	known := now == [2]int{}
	for i := range r.Goals {
		g := &r.Goals[i]
		if g.Score != now {
			continue
		}
		known = true
		before := now
		before[g.Side]--
		if prev.Score == before && g.Read == "" {
			g.Read, g.Miss = mmss(int(e.elapsedMs()/1000)), false
		}
	}
	if !known && len(r.Wrong) < 20 {
		r.Wrong = append(r.Wrong, fmt.Sprintf("%s에 %d:%d를 %d:%d로 읽음", mmss(int(e.elapsedMs()/1000)), prev.Score[0], prev.Score[1], now[0], now[1]))
	}
	return false
}

// 화면 시계가 들어왔을 때. true면 평소 처리를 하지 않는다.
func (e *Engine) replayClock(sec int) bool {
	r := e.M.Replay
	if r == nil {
		return false
	}
	if r.Seek {
		start, capm := periodBase(e.M.Status)
		if capm == 0 || sec < r.Target-60 || sec > r.Target+180 || sec < start*60 {
			return true
		}
		e.setClock(int64(sec)*1000+300, true)
		e.M.Clock.Touched = true
		r.Last = e.elapsedMs()
		if e.M.Screen.Has && e.M.Screen.Score == r.Want {
			e.replayReady()
		}
		return true
	}
	// 전반 추가시간을 지나던 시계가 45분으로 돌아왔으면 후반이 시작된 것이다
	if e.M.Status == "1H" && sec >= 45*60 && sec < 48*60 && e.elapsedMs()-int64(sec)*1000 > 75_000 {
		e.setStatus("2H")
		e.setClock(int64(sec)*1000+300, true)
		e.M.Clock.Touched = true
		r.Last = e.elapsedMs()
		return true
	}
	return false
}

func (e *Engine) replayAlert(kind string, side int, ev *Event) {
	r := e.M.Replay
	if r == nil || ev == nil {
		return
	}
	switch kind {
	case "yellow", "red":
		r.Cards++
	case "sub":
		r.Subs++
	case "goal", "scorer":
		for i := range r.Goals {
			if g := &r.Goals[i]; ev.Player != "" && g.Side == side && g.Min == ev.Min && g.Extra == ev.Extra {
				g.Named = true
				return
			}
		}
	}
}

func (a *App) replaySource(id int) (Snapshot, error) {
	if id == builtinReplay {
		return builtinMatch(), nil
	}
	a.repMu.Lock()
	defer a.repMu.Unlock()
	if a.repID == id {
		return a.repSnap, nil
	}
	f, err := a.API.fixture(id)
	if err != nil {
		return Snapshot{}, err
	}
	a.repID, a.repSnap = id, convert(f)
	return a.repSnap, nil
}

// ---------- 넣어 둔 경기: 2026년 12월 20일 아스널 3 : 2 맨체스터 유나이티드 ----------

type mp struct {
	n    int
	name string
}

var arsXI = []mp{{1, "David Raya"}, {5, "Piero Hincapié"}, {6, "Gabriel"}, {15, "Ezri Konsa"}, {4, "Ben White"}, {39, "Bruno Guimarães"}, {41, "Declan Rice"}, {17, "Christos Tzolis"}, {8, "Martin Ødegaard"}, {20, "Noni Madueke"}, {29, "Kai Havertz"}}
var arsBench = []mp{{13, "Kepa Arrizabalaga"}, {2, "William Saliba"}, {10, "Eberechi Eze"}, {12, "Jurriën Timber"}, {14, "Viktor Gyökeres"}, {23, "Mikel Merino"}, {33, "Riccardo Calafiori"}, {36, "Martín Zubimendi"}, {56, "Max Dowman"}}
var munXI = []mp{{1, "Senne Lammens"}, {2, "Diogo Dalot"}, {23, "Luke Shaw"}, {5, "Harry Maguire"}, {3, "Noussair Mazraoui"}, {37, "Kobbie Mainoo"}, {17, "Andrey Santos"}, {7, "Mason Mount"}, {8, "Bruno Fernandes"}, {19, "Bryan Mbeumo"}, {9, "Marcus Rashford"}}
var munBench = []mp{{12, "Karl Darlow"}, {10, "Matheus Cunha"}, {11, "Joshua Zirkzee"}, {13, "Patrick Dorgu"}, {16, "Amad Diallo"}, {18, "Youri Tielemans"}, {26, "Ayden Heaven"}, {31, "Shea Lacey"}, {55, "Reece Munro"}}

// kind, 팀, 등번호, 상대 등번호(도움이나 들어온 선수), 분, 추가시간
var builtinEvents = []struct {
	kind          string
	side, p, a    int
	minute, extra int
}{
	{"goal", 0, 17, 6, 7, 0}, {"goal", 0, 5, 4, 32, 0}, {"yellow", 1, 7, 0, 35, 0}, {"yellow", 0, 17, 0, 45, 1}, {"yellow", 0, 6, 0, 45, 2}, {"pen", 1, 8, 0, 45, 4},
	{"sub", 1, 7, 13, 46, 0}, {"goal", 0, 29, 4, 49, 0}, {"goal", 1, 8, 9, 53, 0}, {"yellow", 1, 17, 0, 64, 0}, {"sub", 1, 17, 18, 66, 0}, {"yellow", 1, 9, 0, 74, 0},
	{"sub", 0, 4, 12, 75, 0}, {"sub", 0, 20, 10, 75, 0}, {"sub", 1, 19, 31, 79, 0}, {"sub", 1, 37, 10, 79, 0}, {"yellow", 1, 3, 0, 83, 0},
	{"sub", 0, 39, 36, 83, 0}, {"sub", 0, 8, 23, 83, 0}, {"sub", 1, 3, 11, 89, 0},
}

func builtinMatch() Snapshot {
	s := Snapshot{FixtureID: builtinReplay, League: "프리미어리그", Kickoff: time.Date(2026, 12, 20, 16, 30, 0, 0, time.UTC).UnixMilli(), Status: "FT", Elapsed: 90, Score: [2]int{3, 2}}
	mk := func(side int, in []mp) []Player {
		out := []Player{}
		for _, p := range in {
			out = append(out, Player{ID: 9000 + side*100 + p.n, Name: p.name, Num: p.n})
		}
		return out
	}
	s.Teams[0] = Team{ID: 42, Orig: "Arsenal", Logo: safeLogo("https://media.api-sports.io/football/teams/42.png"), Color: "#D5121E", Formation: "4-2-3-1", XI: mk(0, arsXI), Bench: mk(0, arsBench)}
	s.Teams[1] = Team{ID: 33, Orig: "Manchester United", Logo: safeLogo("https://media.api-sports.io/football/teams/33.png"), Color: "#1F4FC4", Formation: "4-2-3-1", XI: mk(1, munXI), Bench: mk(1, munBench)}
	for i := range s.Teams {
		gridFromFormation(&s.Teams[i])
	}
	name := func(side, n int) (int, string) {
		if n == 0 {
			return 0, ""
		}
		for _, p := range append(append([]Player{}, s.Teams[side].XI...), s.Teams[side].Bench...) {
			if p.Num == n {
				return p.ID, p.Name
			}
		}
		panic(fmt.Sprintf("등번호 %d", n))
	}
	count := map[string]int{}
	for _, x := range builtinEvents {
		ev := Event{Kind: x.kind, Side: x.side, Min: x.minute, Extra: x.extra}
		ev.PID, ev.Player = name(x.side, x.p)
		ev.AID, ev.Assist = name(x.side, x.a)
		base := strings.Join([]string{x.kind, fmt.Sprint(x.side), fmt.Sprint(ev.PID), ""}, "|")
		count[base]++
		ev.Key = fmt.Sprintf("%s|%d", base, count[base])
		s.Events = append(s.Events, ev)
	}
	return s
}

// 설명서 맨 앞에 Dev 버전에서만 넣는다
const replayGuide = `<section><h2>다시보기로 시험하기 (Dev 버전)</h2><ol>
<li>본 프로그램(SoccerCast.exe)이 켜져 있으면 저절로 꺼집니다. 둘은 함께 켤 수 없습니다.</li>
<li>쿠팡플레이에서 아스널 vs 맨유 다시보기를 별도 크롬 창으로 띄웁니다.</li>
<li>조작판의 다시보기 시험에서 중계 창 연결을 누르고 그 창을 고릅니다.</li>
<li>점수판 전체를 네모로 한 번 감싸고, 읽은 점수와 시계가 맞으면 이대로 읽기 시작을 누릅니다.</li>
<li>골 장면 목록에서 시각 버튼을 누르고, 쿠팡플레이를 안내한 위치로 옮겨 재생합니다. 골이 들어가면 알림이 뜨고 목록에 읽은 시각이 적힙니다. 득점자는 1분 안에 따라옵니다.</li>
<li>킥오프부터 끝까지 틀 때는 전반이 끝나면 전반 종료, 후반이 시작되면 후반 시작을 누릅니다.</li>
<li>끝나면 결과 복사를 눌러 만든 사람에게 붙여넣어 보냅니다.</li></ol>
<p>화면이 검게 들어오면 쿠팡플레이가 캡처를 막고 있는 것입니다. 그때는 골 버튼이나 데이터로 받기를 씁니다. 설정과 고친 이름은 본 프로그램과 따로 저장됩니다. 잡아 둔 점수판 자리는 함께 씁니다.</p></section>`

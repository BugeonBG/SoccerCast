package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func kinds(as []Alert) (s []string) {
	for _, a := range as {
		k := a.Kind
		if a.Event != nil && a.Event.Player != "" {
			k += ":" + a.Event.Player
		}
		s = append(s, k)
	}
	return
}
func eq(t *testing.T, got []string, want ...string) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) && !(len(got) == 0 && len(want) == 0) {
		t.Fatalf("got %s want %s", g, w)
	}
}
func setup() (*Engine, *[]Alert, *Names) {
	as := &[]Alert{}
	e := newEngine(func(k string, p any) { *as = append(*as, p.(Alert)) })
	return e, as, &Names{Teams: map[string]TeamName{}, Players: map[string]string{}}
}
func snap(st string, el int, h, a int, ev ...Event) Snapshot {
	s := Snapshot{FixtureID: 1, Status: st, Elapsed: el, Score: [2]int{h, a}, Events: ev}
	s.Teams[0] = Team{ID: 47, Orig: "Tottenham"}
	s.Teams[1] = Team{ID: 42, Orig: "Arsenal"}
	return s
}
func g(key string, side, min int, p string) Event {
	return Event{Key: "goal|" + key, Kind: "goal", Side: side, Min: min, Player: p}
}

func TestGoalWithScorer(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("1H", 5, 0, 0), n, "all")
	e.apply(snap("1H", 10, 1, 0, g("a", 0, 10, "가")), n, "all")
	eq(t, kinds(*as), "goal:가")
	e.apply(snap("1H", 11, 1, 0, g("a", 0, 10, "가")), n, "all")
	eq(t, kinds(*as), "goal:가")
	if e.M.Teams[0].Name != "토트넘" {
		t.Fatal(e.M.Teams[0].Name)
	}
}
func TestScoreFirstThenScorer(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("1H", 5, 0, 0), n, "all")
	e.apply(snap("1H", 10, 1, 0), n, "all")
	e.apply(snap("1H", 11, 1, 0, g("a", 0, 10, "가")), n, "all")
	e.apply(snap("1H", 12, 1, 0, g("a", 0, 10, "가")), n, "all")
	eq(t, kinds(*as), "goal", "scorer:가")
}
func TestEventFirstThenScore(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("1H", 5, 0, 0), n, "all")
	e.apply(snap("1H", 10, 0, 0, g("a", 0, 10, "가")), n, "all")
	eq(t, kinds(*as))
	e.apply(snap("1H", 11, 1, 0, g("a", 0, 10, "가")), n, "all")
	eq(t, kinds(*as), "goal:가")
}
func TestJoinMidMatchSilent(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("2H", 60, 2, 1, g("a", 0, 10, "가"), g("b", 0, 20, "나"), g("c", 1, 30, "다")), n, "all")
	eq(t, kinds(*as))
	if e.scores() != [2]int{2, 1} || len(e.M.Events) != 3 {
		t.Fatal(e.scores())
	}
	if m, _ := e.minute(); m != 60 {
		t.Fatal(m)
	}
}
func TestManualGoalThenAPI(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("1H", 5, 0, 0), n, "all")
	e.manualEvent(Event{Kind: "goal", Side: 0}, false) // 득점자 모름
	if e.score(0) != 1 {
		t.Fatal("manual")
	}
	e.apply(snap("1H", 9, 0, 0), n, "all") // API는 아직
	if e.score(0) != 1 {
		t.Fatal("API가 되돌림")
	}
	e.apply(snap("1H", 10, 1, 0, g("a", 0, 10, "가")), n, "all")
	if e.score(0) != 1 || len(e.M.Events) != 1 {
		t.Fatal(e.score(0), e.M.Events)
	}
	eq(t, kinds(*as), "goal", "scorer:가")
	e.manualEvent(Event{Kind: "goal", Side: 1, Player: "다"}, false) // 득점자까지 입력
	e.apply(snap("1H", 20, 1, 1, g("a", 0, 10, "가")), n, "all")
	e.apply(snap("1H", 21, 1, 1, g("a", 0, 10, "가"), g("d", 1, 20, "다")), n, "all")
	eq(t, kinds(*as), "goal", "scorer:가", "goal:다")
	if e.scores() != [2]int{1, 1} || len(e.M.Events) != 2 {
		t.Fatal(e.scores(), len(e.M.Events))
	}
}
func TestVARCancelAndRescore(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("1H", 5, 0, 0), n, "all")
	e.apply(snap("1H", 10, 1, 0, g("a", 0, 10, "가")), n, "all")
	e.apply(snap("1H", 12, 0, 0), n, "all")
	e.apply(snap("1H", 30, 1, 0, g("a", 0, 30, "가")), n, "all")
	eq(t, kinds(*as), "goal:가", "cancel", "goal:가")
}
func TestManualCancelBeforeAPI(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("1H", 5, 0, 0), n, "all")
	e.apply(snap("1H", 10, 1, 0, g("a", 0, 10, "가")), n, "all")
	e.deleteEvent("goal|a")
	if e.score(0) != 0 || len(e.M.Events) != 0 {
		t.Fatal("삭제")
	}
	e.apply(snap("1H", 11, 1, 0, g("a", 0, 10, "가")), n, "all")
	if e.score(0) != 0 || len(e.M.Events) != 0 {
		t.Fatal("되살아남")
	}
	e.apply(snap("1H", 12, 0, 0), n, "all")
	if e.score(0) != 0 || e.M.Offset[0] != 0 {
		t.Fatal(e.score(0), e.M.Offset)
	}
	eq(t, kinds(*as), "goal:가")
}
func TestCardsAndDupes(t *testing.T) {
	e, as, n := setup()
	y := Event{Key: "yellow|0|7||1", Kind: "yellow", Side: 0, Min: 20, PID: 7, Player: "라"}
	e.apply(snap("1H", 5, 0, 0), n, "all")
	e.setClock(20*60000, true)
	e.manualEvent(Event{Kind: "yellow", Side: 0, Player: "라"}, false)
	e.apply(snap("1H", 21, 0, 0, y), n, "all")
	eq(t, kinds(*as), "yellow:라")
	if len(e.M.Events) != 1 {
		t.Fatal(e.M.Events)
	}
}
func TestStatusUserAhead(t *testing.T) {
	e, _, n := setup()
	e.apply(snap("NS", 0, 0, 0), n, "all")
	e.setStatus("1H")
	e.apply(snap("NS", 0, 0, 0), n, "all")
	if e.M.Status != "1H" {
		t.Fatal("되돌아감")
	}
	base := e.M.Clock.Anchor
	e.apply(snap("1H", 1, 0, 0), n, "all")
	if e.M.Status != "1H" || e.M.Clock.Anchor != base {
		t.Fatal("시계 리셋")
	}
	e.apply(snap("HT", 45, 0, 0), n, "all")
	e.apply(snap("2H", 46, 0, 0), n, "all")
	if m, _ := e.minute(); e.M.Status != "2H" || m != 46 {
		t.Fatal(e.M.Status, m)
	}
}
func TestConvertOwnGoalSubShootout(t *testing.T) {
	raw := `{"fixture":{"id":5,"timestamp":1,"status":{"short":"PEN","elapsed":120,"extra":null}},"league":{"id":39,"name":"x"},
	"teams":{"home":{"id":1,"name":"H"},"away":{"id":2,"name":"A"}},"goals":{"home":1,"away":1},"score":{"penalty":{"home":4,"away":3}},
	"lineups":[{"team":{"id":1,"colors":null},"formation":"4-4-2","startXI":[{"player":{"id":10,"name":"h1","number":1,"pos":"G","grid":null}}],"substitutes":[{"player":{"id":19,"name":"h9","number":9,"pos":"F","grid":null}}],"coach":{"name":null}},
	{"team":{"id":2,"colors":{"player":{"primary":"ff0000"}}},"formation":null,"startXI":[{"player":{"id":20,"name":"a1","number":1,"pos":"G","grid":"1:1"}}],"substitutes":[],"coach":{"name":"c"}}],
	"events":[{"time":{"elapsed":10,"extra":null},"team":{"id":2},"player":{"id":10,"name":"h1"},"assist":{"id":null,"name":null},"type":"Goal","detail":"Own Goal","comments":null},
	{"time":{"elapsed":50,"extra":null},"team":{"id":1},"player":{"id":19,"name":"h9"},"assist":{"id":10,"name":"h1"},"type":"subst","detail":"Substitution 1","comments":null},
	{"time":{"elapsed":120,"extra":1},"team":{"id":1},"player":{"id":19,"name":"h9"},"assist":{"id":null,"name":null},"type":"Goal","detail":"Penalty","comments":"Penalty Shootout"}]}`
	var f apiFixture
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatal(err)
	}
	s := convert(f)
	if s.Status != "FT" || !s.HasPen || s.Pen != [2]int{4, 3} || len(s.Events) != 2 {
		t.Fatalf("%+v", s)
	}
	if s.Events[0].Kind != "own" || s.Events[0].Side != 1 {
		t.Fatalf("%+v", s.Events[0])
	}
	if s.Events[1].Player != "h1" || s.Events[1].Assist != "h9" {
		t.Fatalf("%+v", s.Events[1])
	}
	if s.Teams[1].Color != "#FF0000" || s.League != "프리미어리그" {
		t.Fatal(s.Teams[1].Color, s.League)
	}
}

// 무료 요금제(하루 100번)로 90분 경기를 끝까지 따라갈 수 있는지
func TestFreeQuotaLastsMatch(t *testing.T) {
	now := time.Unix(0, 0)
	kick := now.Add(2 * time.Hour)
	rem, polls, worst := 94, 0, time.Duration(0)
	for i := 0; i < 1000; i++ {
		m := int(now.Sub(kick).Minutes())
		s := snap("NS", 0, 0, 0)
		s.Kickoff = kick.UnixMilli()
		if kick.Sub(now) < 40*time.Minute {
			s.Teams[0].XI = []Player{{}}
		}
		switch {
		case now.Before(kick):
		case m < 49:
			s.Status, s.Elapsed = "1H", min(m+1, 45)
		case m < 65:
			s.Status, s.Elapsed = "HT", 45
		case m < 117:
			s.Status, s.Elapsed = "2H", min(m-19, 90)
		default:
			t.Logf("조회 %d번, 남음 %d, 경기 중 가장 긴 간격 %v", polls, rem, worst)
			if rem < 1 {
				t.Fatal("한도 초과")
			}
			return
		}
		rem--
		polls++
		d := nextPoll(s, rem, 100, 0, now)
		if (s.Status == "1H" || s.Status == "2H") && d > worst {
			worst = d
		}
		now = now.Add(d)
	}
	t.Fatal("끝나지 않음")
}

func TestPlayerNames(t *testing.T) {
	n := &Names{Players: map[string]string{"7": "브페"}}
	for in, want := range map[string]string{"D. Rice": "라이스", "Declan Rice": "라이스", "M. Ødegaard": "외데고르", "Martin Odegaard": "외데고르",
		"Casemiro": "카세미루", "Gabriel Magalhães": "마갈량이스", "V. van Dijk": "판데이크", "Virgil van Dijk": "판데이크", "Heung-Min Son": "손흥민", "Son Heung-Min": "손흥민", "X. Unknown": "X. Unknown", "": "",
		"E. Buendía": "부엔디아", "Emiliano Buendía Stati": "부엔디아", "T. Harwood-Bellis": "하우드벨리스", "Nico O'Reilly": "오라일리", "J. van Hecke": "판헤커", "Ao Tanaka": "다나카", "Tarik Muharemović": "무하레모비치", "Unai Emery": "에메리"} {
		if g := n.player(1, in); g != want {
			t.Errorf("%q → %q, want %q", in, g, want)
		}
	}
	if n.player(7, "Bruno Fernandes") != "브페" {
		t.Error("직접 고친 이름이 우선이어야 한다")
	}
}

func TestHTTPGuardsAndErrors(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-apisports-key") != "good" {
			w.Write([]byte(`{"errors":{"token":"Error/Missing application key."},"response":[]}`))
			return
		}
		w.Write([]byte(`{"errors":[],"response":{"subscription":{"plan":"Free"},"requests":{"current":3,"limit_day":100}}}`))
	}))
	defer fake.Close()
	a := newApp(t.TempDir(), fake.URL)
	h := a.handler()
	do := func(host, origin, ct, path, body string) int {
		r := httptest.NewRequest("POST", path, http.NoBody)
		if body != "" {
			r = httptest.NewRequest("POST", path, strings.NewReader(body))
		}
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	js := "application/json"
	for _, c := range []struct {
		want                         int
		host, origin, ct, path, body string
	}{
		{200, "localhost:7780", "http://localhost:7780", js, "/api/cmd", `{"cmd":"status","s":"1H"}`},
		{403, "localhost:7780", "https://evil.example", js, "/api/cmd", `{"cmd":"manual"}`},
		{403, "evil.example", "", js, "/api/cmd", `{"cmd":"manual"}`},
		{403, "localhost:7780", "", "text/plain", "/api/cmd", `{"cmd":"manual"}`},
		{400, "localhost:7780", "", js, "/api/key", `{"key":"bad"}`},
		{200, "localhost:7780", "", js, "/api/key", `{"key":"good"}`},
		{400, "localhost:7780", "", js, "/api/cmd", `{"cmd":"event","side":7}`},
	} {
		if got := do(c.host, c.origin, c.ct, c.path, c.body); got != c.want {
			t.Fatalf("%+v → %d", c, got)
		}
	}
	if a.API.Remaining != 97 {
		t.Fatal(a.API.Remaining)
	}
}

func TestScreenGoals(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("1H", 5, 0, 0), n, "lineup")
	e.screenScore(0, 0)
	e.screenScore(1, 0)
	eq(t, kinds(*as), "goal")
	if e.scores() != [2]int{1, 0} || !e.setScorer(e.M.Events[0].Key, Event{Kind: "goal", Player: "가"}) {
		t.Fatal(e.scores())
	}
	eq(t, kinds(*as), "goal", "scorer:가")
	e.manualEvent(Event{Kind: "goal", Side: 1}, false) // 화면보다 버튼이 먼저
	e.screenScore(1, 0)
	e.screenScore(1, 1)
	if e.scores() != [2]int{1, 1} || len(*as) != 3 {
		t.Fatal(e.scores(), kinds(*as))
	}
	e.screenScore(1, 0) // VAR
	if e.scores() != [2]int{1, 0} || len(e.M.Events) != 1 {
		t.Fatal(e.scores(), e.M.Events)
	}
	eq(t, kinds(*as), "goal", "scorer:가", "goal", "cancel")
	e.apply(snap("1H", 30, 3, 3), n, "lineup") // 라인업만 받을 때는 데이터 점수를 무시
	if e.scores() != [2]int{1, 0} {
		t.Fatal(e.scores())
	}
}

func TestScreenThenDataScorer(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("1H", 5, 0, 0), n, "all")
	e.screenScore(0, 0)
	e.screenScore(1, 0)
	e.apply(snap("1H", 10, 1, 0, g("a", 0, 10, "가")), n, "all")
	e.apply(snap("1H", 20, 1, 1, g("a", 0, 10, "가"), g("b", 1, 20, "나")), n, "all") // 데이터가 먼저
	e.screenScore(1, 1)
	if e.scores() != [2]int{1, 1} || len(e.M.Events) != 2 {
		t.Fatal(e.scores(), e.M.Events)
	}
	eq(t, kinds(*as), "goal", "scorer:가", "goal:나")
}

func TestScreenJoinMidMatchAndSwitch(t *testing.T) {
	e, as, n := setup()
	e.screenScore(2, 1)
	if e.scores() != [2]int{2, 1} || len(*as) != 0 {
		t.Fatal(e.scores(), kinds(*as))
	}
	e, as, n = setup()
	e.apply(snap("1H", 5, 0, 0), n, "lineup")
	e.screenScore(0, 0)
	e.screenScore(1, 0)
	e.M.Quiet = true // 데이터로 바꿔도 지난 골을 다시 알리지 않는다
	y := Event{Key: "yellow|0|7||1", Kind: "yellow", Side: 0, Min: 8, PID: 7, Player: "라"}
	e.apply(snap("1H", 20, 1, 0, y, g("a", 0, 10, "가")), n, "all")
	e.apply(snap("1H", 21, 1, 0, y, g("a", 0, 10, "가")), n, "all")
	eq(t, kinds(*as), "goal")
	if e.scores() != [2]int{1, 0} || !e.V.Alerts || len(e.M.Events) != 2 {
		t.Fatal(e.scores(), e.V.Alerts, e.M.Events)
	}
}

func TestScreenClock(t *testing.T) {
	e, _, _ := setup()
	e.screenClock(65)
	if m, _ := e.minute(); e.M.Status != "1H" || m != 2 {
		t.Fatal(e.M.Status, m)
	}
	e.setClock(48*60_000+20_000, true)
	e.setStatus("HT")      // 직접 누른 전반 종료
	e.screenClock(30 * 60) // 하프타임에 나온 하이라이트의 시계
	e.screenClock(48*60 + 24)
	if e.M.Status != "HT" {
		t.Fatal("하프타임이 풀림")
	}
	e.screenClock(45*60 + 3)
	if m, _ := e.minute(); e.M.Status != "2H" || m != 46 {
		t.Fatal(e.M.Status, m)
	}
	e.screenClock(12 * 60)
	if m, _ := e.minute(); m != 46 {
		t.Fatal("후반에 전반 시계를 따라감")
	}
}

// 데이터가 중계보다 먼저 전반이 끝났다고 알려도, 화면의 추가시간 시계가 가는 동안에는 전반이다
func TestBreakBeforeScreen(t *testing.T) {
	e, _, n := setup()
	e.apply(snap("1H", 45, 0, 0), n, "all")
	e.screenClock(48 * 60)
	e.apply(snap("HT", 45, 0, 0), n, "all")
	if m, x := e.minute(); e.M.Status != "1H" || m != 45 || x != 4 || e.holdAt == 0 {
		t.Fatal(e.M.Status, m, x)
	}
	e.clkSeen -= holdBreak + 1
	e.apply(snap("HT", 45, 0, 0), n, "all")
	if e.M.Status != "HT" || e.holdAt != 0 {
		t.Fatal(e.M.Status)
	}
	e.screenClock(48*60 + 30) // 다시 보기 때문에 점수판이 잠깐 사라졌던 것이다
	if m, x := e.minute(); e.M.Status != "1H" || m != 45 || x != 4 {
		t.Fatal(e.M.Status, m, x)
	}
	e.clkSeen -= holdBreak + 1
	e.apply(snap("HT", 45, 0, 0), n, "all")
	e.screenClock(45*60 + 4)
	if e.M.Status != "2H" {
		t.Fatal(e.M.Status)
	}
	e.apply(snap("2H", 46, 0, 0), n, "all")
	e.screenClock(98 * 60)
	e.apply(snap("FT", 90, 0, 0), n, "all")
	if e.M.Status != "2H" {
		t.Fatal(e.M.Status)
	}
	e.holdAt -= 5 * 60_000 // 시계를 계속 잘못 읽더라도 언젠가는 끝난다
	e.apply(snap("FT", 90, 0, 0), n, "all")
	if e.M.Status != "FT" {
		t.Fatal(e.M.Status)
	}
}

func TestFillScorers(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("1H", 5, 0, 0), n, "scorer")
	e.screenScore(0, 0)
	e.screenScore(1, 0)
	if e.scorerNeeded() == 0 {
		t.Fatal("조회가 필요함")
	}
	e.apply(snap("1H", 10, 0, 0), n, "scorer") // 데이터가 아직 늦음
	eq(t, kinds(*as), "goal")
	a, b := g("a", 0, 10, "가"), g("b", 0, 14, "나")
	b.Kind = "pen"
	e.apply(snap("1H", 11, 1, 0, a), n, "scorer")
	eq(t, kinds(*as), "goal", "scorer:가")
	if e.scorerNeeded() != 0 {
		t.Fatal("더 조회하면 안 됨")
	}
	time.Sleep(2 * time.Millisecond)
	e.setClock(13*60000, true)
	e.screenScore(2, 0)
	e.apply(snap("1H", 14, 1, 0, a), n, "scorer") // 앞 골의 득점자를 새 골에 붙이면 안 된다
	e.apply(snap("1H", 14, 2, 0, a), n, "scorer") // 점수만 먼저 옴
	if e.M.Events[1].Player != "" {
		t.Fatal(e.M.Events)
	}
	e.apply(snap("1H", 15, 2, 0, a, b), n, "scorer")
	eq(t, kinds(*as), "goal", "scorer:가", "goal", "scorer:나")
	if e.scores() != [2]int{2, 0} || e.M.Events[1].Kind != "pen" || e.M.Events[1].Min != 14 {
		t.Fatal(e.scores(), e.M.Events)
	}
	e.setClock(19*60000, true)
	e.manualEvent(Event{Kind: "goal", Side: 1, Player: "직접"}, false) // 직접 고른 이름은 덮어쓰지 않는다
	e.apply(snap("1H", 20, 2, 1, a, b, g("c", 1, 20, "다")), n, "scorer")
	if e.M.Events[2].Player != "직접" {
		t.Fatal(e.M.Events)
	}
}

func TestFillScorerAfterJoiningMidMatch(t *testing.T) {
	e, as, n := setup()
	e.apply(snap("2H", 60, 1, 0, g("a", 0, 10, "가")), n, "scorer")
	e.screenScore(1, 0)
	e.screenScore(2, 0)
	e.apply(snap("2H", 62, 2, 0, g("a", 0, 10, "가"), g("a2", 0, 61, "가")), n, "scorer")
	eq(t, kinds(*as), "goal", "scorer:가")
	if len(e.M.Events) != 2 || e.scores() != [2]int{2, 0} {
		t.Fatal(e.M.Events)
	}
}

func TestPredictions(t *testing.T) {
	e, as, _ := setup()
	in := []Prediction{{Name: " 가 ", Kind: "score", H: 2, A: 1}, {Name: "나", Kind: "score", H: 1, A: 0}, {Name: "다", Kind: "wdl", Pick: 0}, {Name: "라", Kind: "wdl", Pick: 2}, {Name: "가", Kind: "wdl", Pick: 1}}
	if err := e.P.add(in); err != nil || len(e.P.List) != 5 {
		t.Fatal(err, e.P.List)
	}
	st := func() (s string) {
		for _, x := range e.P.judged(e.scores(), e.M.Status) {
			s += x.St + " "
		}
		return
	}
	if st() != "live live live live live " {
		t.Fatal(st())
	}
	e.setStatus("1H")
	e.manualEvent(Event{Kind: "goal", Side: 0}, true)
	if st() != "live now now live live " {
		t.Fatal(st())
	}
	e.manualEvent(Event{Kind: "goal", Side: 1}, true)
	if st() != "live out live now live " {
		t.Fatal(st())
	}
	e.cancelLastGoal(1) // VAR
	if st() != "live now now live live " {
		t.Fatal(st())
	}
	if e.announceWinners() == nil {
		t.Fatal("끝나기 전에 발표됨")
	}
	e.P.Closed = true
	if e.P.add(in[:1]) == nil {
		t.Fatal("마감 뒤에 추가됨")
	}
	e.P.Closed = false
	e.P.add([]Prediction{{Name: "나", Kind: "score", H: 1, A: 1}, {Name: "마", Kind: "score", H: 1, A: 0}})
	e.setStatus("FT")
	if st() != "lose lose win lose lose win " {
		t.Fatal(st())
	}
	if e.announceWinners() != nil || (*as)[len(*as)-1].Count != 2 || e.V.Scene != "pred" {
		t.Fatal(*as)
	}
	for _, bad := range []Prediction{{Name: "", Kind: "score"}, {Name: "x", Kind: "score", H: 40}, {Name: "x", Kind: "wdl", Pick: 5}, {Name: "x", Kind: "?"}} {
		if e.P.add([]Prediction{bad}) == nil {
			t.Fatal(bad)
		}
	}
	e.newGame(newMatch())
	if len(e.P.List) != 0 {
		t.Fatal("끝난 경기의 예측이 남음")
	}
	e.P.add(in)
	e.newGame(newMatch())
	if len(e.P.List) != 5 {
		t.Fatal("미리 받은 예측이 사라짐")
	}
}

func TestReplay(t *testing.T) {
	full := builtinMatch()
	names := &Names{Teams: map[string]TeamName{}, Players: map[string]string{}}
	al := []string{}
	e := newEngine(func(k string, p any) { al = append(al, p.(Alert).Kind) })
	e.M.Mode = "replay"
	tick := func() { e.replayTick(full, names, "all") }
	tick()
	r := e.M.Replay
	if len(r.Goals) != 5 || e.M.Teams[0].KitVar != "home" || e.M.Teams[1].KitVar != "away" || e.M.Teams[1].Color != e.M.Teams[1].Kit.Body || len(e.M.Teams[1].XI) != 11 {
		t.Fatalf("%+v", r.Goals)
	}
	for _, x := range append(append([]Player{}, e.M.Teams[0].XI...), append(e.M.Teams[0].Bench, append(e.M.Teams[1].XI, e.M.Teams[1].Bench...)...)...) {
		if x.Name == x.Orig {
			t.Errorf("한글 이름 없음: %s", x.Orig)
		}
	}
	for i, g := range r.Goals { // 골마다: 건너뛰기 → 화면 시계 → 점수 → 득점자
		before := g.Score
		before[g.Side]--
		e.replaySeek(full, names, g.Pre, minPeriod(g.Min))
		tick()
		if e.scores() != before || !r.Seek || e.M.Clock.Running {
			t.Fatalf("골 %d 이동: %v", i, e.scores())
		}
		e.screenScore(before[0], before[1])
		e.screenClock(300 * 60 / 60) // 아직 옮기지 않은 화면
		if i > 0 && !r.Seek {
			t.Fatal("엉뚱한 위치에서 시작했다")
		}
		sec := (g.Min+g.Extra-1)*60 + 40
		e.screenClock(g.Pre + 5)
		if r.Seek || !e.M.Clock.Running {
			t.Fatalf("골 %d 시작 안 됨", i)
		}
		al = nil
		e.setClock(int64(sec)*1000, true)
		tick()
		if e.scores() != before {
			t.Fatalf("골 %d: 화면보다 먼저 공개", i)
		}
		al = nil
		e.screenScore(g.Score[0], g.Score[1])
		if len(al) != 1 || al[0] != "goal" || r.Goals[i].Read == "" || r.Goals[i].Named {
			t.Fatalf("골 %d: %v %+v", i, al, r.Goals[i])
		}
		e.setClock(int64(sec+50)*1000, true)
		tick()
		if !r.Goals[i].Named || e.scores() != g.Score {
			t.Fatalf("골 %d 득점자: %v", i, al)
		}
		e.setClock(int64(sec+20)*1000, true) // 시계를 조금 되맞춰도 그대로
		al = nil
		tick()
		if e.scores() != g.Score || len(al) != 0 {
			t.Fatalf("골 %d 되돌아감 %v", i, al)
		}
	}
	e.screenScore(3, 7)
	if len(r.Wrong) != 1 {
		t.Fatal(r.Wrong)
	}
}

func TestLanOnlyOverlay(t *testing.T) {
	a := newApp(t.TempDir(), "http://127.0.0.1:1")
	h := a.lanHandler("abc")
	try := func(method, path, remote string) int {
		r := httptest.NewRequest(method, "http://192.168.0.5:7781"+path, strings.NewReader(`{"cmd":"manual"}`))
		r.RemoteAddr = remote
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, x := range []struct {
		m, p, r string
		want    int
	}{
		{"GET", "/abc/overlay", "192.168.0.9:5000", 200}, {"GET", "/abc/fonts/pretendard.woff2", "10.0.0.2:5000", 200}, {"GET", "/abc/kit.js", "10.0.0.2:5000", 200}, {"GET", "/abc/kits.json", "10.0.0.2:5000", 403}, {"GET", "/abc/api/kits", "10.0.0.2:5000", 403},
		{"GET", "/overlay", "192.168.0.9:5000", 403}, {"GET", "/abd/overlay", "192.168.0.9:5000", 403}, {"GET", "/abc/overlay", "8.8.8.8:5000", 403},
		{"GET", "/abc/", "192.168.0.9:5000", 403}, {"POST", "/abc/api/cmd", "192.168.0.9:5000", 403}, {"GET", "/abc/api/fixtures", "192.168.0.9:5000", 403},
		{"POST", "/abc/overlay", "192.168.0.9:5000", 403}, {"GET", "/abc/fonts/../api/ping", "192.168.0.9:5000", 403}, {"GET", "/abc/manual", "192.168.0.9:5000", 403}, {"GET", "/", "192.168.0.9:5000", 403},
	} {
		if got := try(x.m, x.p, x.r); got != x.want {
			t.Errorf("%s %s %s = %d", x.m, x.p, x.r, got)
		}
	}
}

func TestPresets(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir, "http://127.0.0.1:1")
	do := func(c Cmd, ok bool) {
		t.Helper()
		if err := a.run(c); (err == nil) != ok {
			t.Fatalf("%s: %v", c.Cmd, err)
		}
	}
	v := defaultView()
	v.Bg, v.Plate, v.Dark, v.GoalSec, v.Scene = "#17181C", "red;}", "#112233", 12, "board"
	do(Cmd{Cmd: "view", View: &v}, true)
	if a.E.V.Bg != "#17181C" || a.E.V.Plate != "" || a.E.V.Dark != "#112233" {
		t.Fatal(a.E.V)
	}
	do(Cmd{Cmd: "source", S: "screen", Key: "all"}, true)
	do(Cmd{Cmd: "presetSave", S: "  "}, false)
	do(Cmd{Cmd: "presetSave", S: "평소"}, true)
	do(Cmd{Cmd: "presetReset"}, true)
	if a.E.V.Bg != "" || a.E.V.GoalSec != 8 || a.E.V.Scene != "board" || a.Cfg.level() != "scorer" {
		t.Fatal("되돌리기", a.E.V, a.Cfg)
	}
	a = newApp(dir, "http://127.0.0.1:1") // 다시 켜도 남는다
	a.E.V.Scene = "bug"
	do(Cmd{Cmd: "presetLoad", S: "평소"}, true)
	if a.E.V.Bg != "#17181C" || a.E.V.GoalSec != 12 || a.E.V.Scene != "bug" || a.Cfg.level() != "all" {
		t.Fatal("불러오기", a.E.V, a.Cfg)
	}
	do(Cmd{Cmd: "presetLoad", S: "없음"}, false)
	do(Cmd{Cmd: "presetImport", Presets: []Preset{{Name: "평소"}, {Name: "두 번째", Interval: 1}, {}}}, true)
	if len(a.Presets) != 2 || a.Presets[0].View.Bg != "" || a.Presets[0].View.GoalFx != "cast" || a.Presets[1].Interval != 5 {
		t.Fatal(a.Presets)
	}
	many := []Preset{}
	for i := 0; i < 40; i++ {
		many = append(many, Preset{Name: string(rune('가' + i))})
	}
	do(Cmd{Cmd: "presetImport", Presets: many}, false)
	do(Cmd{Cmd: "presetDel", S: "평소"}, true)
	if len(a.Presets) != 1 || a.Presets[0].Name != "두 번째" {
		t.Fatal(a.Presets)
	}
}

// 배포할 버전의 패치노트를 빠뜨리지 않는다
func TestNotes(t *testing.T) {
	b, _ := os.ReadFile("VERSION")
	n := patchNotes()
	if len(n) == 0 || n[0].Ver != strings.TrimSpace(string(b)) {
		t.Fatal("web/notes.txt 맨 위에 VERSION 의 내용을 적으세요")
	}
	for i, x := range n {
		if len(x.Items) == 0 || i > 0 && !newer(n[i-1].Ver, x.Ver) {
			t.Fatal("패치노트 순서나 내용", x)
		}
		for _, it := range x.Items {
			if it.Kind != "추가" && it.Kind != "개선" && it.Kind != "수정" {
				t.Fatal(it)
			}
		}
	}
	dir := t.TempDir()
	if a := newApp(dir, ""); a.Cfg.SeenVer != version {
		t.Fatal("처음 설치")
	}
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"key":"k"}`), 0o600)
	a := newApp(dir, "")
	if a.Cfg.SeenVer != "" {
		t.Fatal("쓰던 사람")
	}
	if a.run(Cmd{Cmd: "notesSeen"}) != nil || newApp(dir, "").Cfg.SeenVer != version || newApp(dir, "").Cfg.Key != "k" {
		t.Fatal("확인")
	}
}

// 영어로 나와 있던 라인업과 기록도 이름 목록이 늘면 한글로 바뀐다. 사용자가 고친 이름은 그대로 둔다
func TestRenameAll(t *testing.T) {
	a := newApp(t.TempDir(), "http://127.0.0.1:1")
	m := &a.E.M
	m.Mode = "api"
	m.Teams[0].Coach = "U. Emery"
	m.Teams[0].XI = []Player{{ID: 1, Name: "E. Buendía", Orig: "E. Buendía"}, {ID: 2, Name: "맥긴이", Orig: "J. McGinn"}, {ID: 3, Name: "Q. Nobody", Orig: "Q. Nobody"}}
	m.Events = []Event{{Key: "a", Kind: "goal", Side: 0, PID: 1, Player: "E. Buendía", AID: 2, Assist: "맥긴이"}, {Key: "b", Kind: "yellow", Side: 1, PID: 9, Player: "A. Tanaka"}}
	if !a.renameAll() || a.renameAll() {
		t.Error("한 번만 바뀌어야 한다")
	}
	x := m.Teams[0].XI
	if x[0].Name != "부엔디아" || x[1].Name != "맥긴이" || x[2].Name != "Q. Nobody" || m.Teams[0].Coach != "에메리" || m.Events[0].Player != "부엔디아" || m.Events[0].Assist != "맥긴이" || m.Events[1].Player != "다나카" {
		t.Errorf("%+v %+v", x, m.Events)
	}
}

// 화면으로 점수를 읽는 동안에는 데이터가 늦거나 흔들려도 점수와 골 기록이 한 번만 올라간다
func TestLateDataNeverCountsTwice(t *testing.T) {
	kinds2 := func(as []Alert) (goals, cancels int) {
		for _, a := range as {
			if a.Kind == "goal" {
				goals++
			}
			if a.Kind == "cancel" {
				cancels++
			}
		}
		return
	}
	for _, level := range []string{"all", "scorer"} {
		e, as, n := setup()
		e.M.Mode = "api"
		e.apply(snap("1H", 5, 0, 0), n, level)
		e.screenScore(0, 0)
		check := func(step string, want [2]int, events, goals int) {
			t.Helper()
			g, c := kinds2(*as)
			cnt := 0
			for _, ev := range e.M.Events {
				if isGoal(ev.Kind) {
					cnt++
				}
			}
			if e.scores() != want || cnt != events || g != goals || c != 0 {
				t.Fatalf("%s %s: 점수 %v 기록 %d 골 알림 %d 취소 %d, %+v", level, step, e.scores(), cnt, g, c, e.M.Events)
			}
		}
		e.screenScore(1, 0)
		check("화면 골", [2]int{1, 0}, 1, 1)
		e.apply(snap("1H", 10, 0, 0), n, level)
		check("데이터 아직", [2]int{1, 0}, 1, 1)
		e.apply(snap("1H", 10, 0, 0, g("a", 0, 10, "가")), n, level)
		check("기록만 먼저", [2]int{1, 0}, 1, 1)
		e.apply(snap("1H", 10, 1, 0), n, level)
		check("점수만", [2]int{1, 0}, 1, 1)
		e.apply(snap("1H", 11, 1, 0, g("a", 0, 10, "가")), n, level)
		check("득점자", [2]int{1, 0}, 1, 1)
		if e.M.Events[0].Player != "가" {
			t.Fatal(e.M.Events)
		}
		for i := 0; i < 3; i++ { // 데이터가 되돌아갔다 온다
			e.apply(snap("1H", 12, 0, 0), n, level)
			check("흔들림", [2]int{1, 0}, 1, 1)
			e.apply(snap("1H", 12, 1, 0, g("a", 0, 10, "가")), n, level)
			check("돌아옴", [2]int{1, 0}, 1, 1)
		}
		e.apply(snap("1H", 13, 1, 0, g("b", 0, 10, "나")), n, level) // 득점자 정정
		check("정정", [2]int{1, 0}, 1, 1)
		if e.M.Events[0].Player != "나" {
			t.Fatal(level, e.M.Events)
		}
		// 데이터가 먼저 알아도 화면이 바뀔 때 한 번만
		e.apply(snap("1H", 20, 1, 1, g("b", 0, 10, "나"), g("c", 1, 20, "다")), n, level)
		check("데이터가 먼저", [2]int{1, 0}, 1, 1)
		e.screenScore(1, 1)
		check("화면이 뒤따름", [2]int{1, 1}, 2, 2)
		e.apply(snap("1H", 21, 1, 1, g("b", 0, 10, "나"), g("c", 1, 20, "다")), n, level)
		check("두 번째 득점자", [2]int{1, 1}, 2, 2)
		// 캡처가 끊긴 뒤에도 이미 센 골을 다시 세지 않는다
		e.M.ScreenAt = 1
		for i := 0; i < 3; i++ {
			e.apply(snap("2H", 50, 1, 1, g("b", 0, 10, "나"), g("c", 1, 20, "다")), n, level)
			check("캡처 끊김", [2]int{1, 1}, 2, 2)
			e.apply(snap("2H", 50, 1, 0, g("b", 0, 10, "나")), n, level)
			check("끊긴 뒤 흔들림", [2]int{1, 1}, 2, 2)
		}
		if level == "all" {
			e.apply(snap("2H", 60, 2, 1, g("b", 0, 10, "나"), g("c", 1, 20, "다"), g("d", 0, 60, "라")), n, level)
			check("데이터로 새 골", [2]int{2, 1}, 3, 3)
			e.M.ScreenAt = nowMs() // 다시 읽기 시작한다
			e.M.Screen = ScreenState{}
			e.screenScore(2, 1)
			check("다시 연결", [2]int{2, 1}, 3, 3)
			e.apply(snap("2H", 61, 2, 1, g("b", 0, 10, "나"), g("c", 1, 20, "다"), g("d", 0, 60, "라")), n, level)
			check("다시 연결 뒤 데이터", [2]int{2, 1}, 3, 3)
		}
	}
}

// 경기 도중에 화면을 연결해 점수를 맞춘 뒤에도 앞선 골의 득점자가 들어온다. 화면이 끊긴 사이의 골은 데이터가 알린다
func TestScreenJoinsMidMatch(t *testing.T) {
	e, as, n := setup()
	e.M.Mode = "api"
	e.apply(snap("2H", 50, 0, 0), n, "all")
	e.screenScore(2, 0)
	e.apply(snap("2H", 51, 2, 0, g("a", 0, 10, "가"), g("b", 0, 30, "나")), n, "all")
	if e.scores() != [2]int{2, 0} || len(e.M.Events) != 2 || len(*as) != 0 {
		t.Fatal(e.scores(), e.M.Events, kinds(*as))
	}
	e.M.ScreenAt = 1
	e.apply(snap("2H", 70, 3, 0, g("a", 0, 10, "가"), g("b", 0, 30, "나"), g("c", 0, 70, "다")), n, "all")
	if e.scores() != [2]int{3, 0} || len(e.M.Events) != 3 {
		t.Fatal(e.scores(), e.M.Events)
	}
	eq(t, kinds(*as), "goal:다")
	// 화면으로 VAR 취소
	e.screenScore(3, 0)
	e.screenScore(2, 0)
	e.apply(snap("2H", 71, 3, 0, g("a", 0, 10, "가"), g("b", 0, 30, "나"), g("c", 0, 70, "다")), n, "all")
	e.apply(snap("2H", 72, 2, 0, g("a", 0, 10, "가"), g("b", 0, 30, "나")), n, "all")
	if e.scores() != [2]int{2, 0} || len(e.M.Events) != 2 {
		t.Fatal(e.scores(), e.M.Events)
	}
}

// 데이터가 제멋대로 늦고 되돌아가고, 도중에 득점자를 직접 고르고, 캡처가 끊겼다 이어져도 골은 한 번씩만 센다
func TestRandomDelays(t *testing.T) {
	for seed := int64(1); seed <= 400; seed++ {
		r := rand.New(rand.NewSource(seed))
		e, as, n := setup()
		e.M.Mode = "api"
		e.apply(snap("1H", 1, 0, 0), n, "all")
		e.screenScore(0, 0)
		var all []Event
		truth, seen := [2]int{}, 0
		at := func(k int) (sc [2]int, evs []Event) {
			for i, ev := range all[:k] {
				sc[ev.Side]++
				if i < k-r.Intn(2) {
					evs = append(evs, ev)
				}
			}
			return
		}
		for min := 2; min < 90; min++ {
			if r.Intn(18) == 0 {
				s := r.Intn(2)
				truth[s]++
				all = append(all, g(fmt.Sprint("k", len(all)), s, min, fmt.Sprint("선수", len(all))))
				e.screenScore(truth[0], truth[1])
			}
			for q := 0; q < 4; q++ {
				e.M.ScreenAt = nowMs()
				k := max(seen, len(all)-r.Intn(3))
				if r.Intn(5) == 0 { // 예전 자료가 돌아온다
					k = max(0, k-1)
				} else {
					seen = k
				}
				sc, evs := at(k)
				e.apply(snap("1H", min, sc[0], sc[1], evs...), n, "all")
				if r.Intn(25) == 0 {
					for _, ev := range e.M.Events {
						if ev.Manual && isGoal(ev.Kind) && ev.Player == "" {
							e.setScorer(ev.Key, Event{Kind: "goal", Player: "직접"})
							break
						}
					}
				}
				if e.scores() != truth {
					t.Fatalf("seed %d %d분: 점수 %v, 실제 %v", seed, min, e.scores(), truth)
				}
			}
		}
		sc, evs := truth, all
		for i := 0; i < 2; i++ {
			e.apply(snap("1H", 90, sc[0], sc[1], evs...), n, "all")
		}
		goals, recs, blank := 0, 0, 0
		for _, a := range *as {
			if a.Kind == "goal" {
				goals++
			}
			if a.Kind == "cancel" {
				t.Fatal(seed, "없는 취소")
			}
		}
		for _, ev := range e.M.Events {
			if isGoal(ev.Kind) {
				recs++
				if ev.Player == "" {
					blank++
				}
			}
		}
		if goals != len(all) || recs != len(all) || blank != 0 {
			t.Fatalf("seed %d: 골 %d, 알림 %d, 기록 %d, 득점자 없음 %d", seed, len(all), goals, recs, blank)
		}
	}
}

func TestSpotValid(t *testing.T) {
	v := defaultView()
	v.Spot = map[string]Spot{"side": {Bug: &Pos{"c", 960, 5000}, Clk: &Pos{"x", 1, 1}}, "pred": {}, "board": {Bug: &Pos{"l", 1, 1}}}
	v = v.valid()
	if len(v.Spot) != 1 || *v.Spot["side"].Bug != (Pos{"c", 960, 1080}) || v.Spot["side"].Clk != nil {
		t.Fatalf("%+v", v.Spot)
	}
}

func TestPollFive(t *testing.T) {
	now := time.Now()
	s := Snapshot{Status: "1H"}
	for _, c := range []struct{ rem, limit, pref, want int }{{7000, 7500, 5, 5}, {80, 100, 5, 15}, {300, 7500, 5, 15}, {7000, 7500, 30, 30}, {7000, 7500, 0, 15}} {
		if d := nextPoll(s, c.rem, c.limit, c.pref, now); d != time.Duration(c.want)*time.Second {
			t.Errorf("%+v: %v", c, d)
		}
	}
}

func TestSizes(t *testing.T) {
	v := defaultView()
	v.LineSize, v.KitSize, v.NameSize, v.Lit = 100, 500, 10, 130
	if v = v.valid(); v.LineSize != 0 || v.KitSize != 160 || v.NameSize != 70 || v.Lit != 130 {
		t.Fatalf("%+v", v)
	}
}

func TestKoreanSpelling(t *testing.T) {
	for in, want := range map[string]string{"N. O&apos;Reilly": "오라일리", "Nico O’Reilly": "오라일리", "N. OReilly": "오라일리", "J. O&#39;Brien": "오브라이언", "Mathis Rayan Cherki": "셰르키", "R. Ait Nouri": "아이트누리",
		"Iliman Cheikh Baroy Ndiaye": "은디아예", "Allan Elias": "알랑", "Fabian Lukas Schär": "셰어", "Zz O'Nobody": "Zz O'Nobody"} {
		if g, _ := korean(in); g != want {
			t.Errorf("%s: %s", in, g)
		}
	}
}

func TestSeat(t *testing.T) {
	e := newEngine(func(string, any) {})
	e.M.Teams[0].XI = []Player{{ID: 1, Orig: "E. Fernandez", Name: "엔소"}}
	e.M.Teams[0].Bench = []Player{{ID: 307123, Orig: "Nico O&apos;Reilly", Name: "오라일리"}, {ID: 5, Orig: "J. Smith"}, {ID: 6, Orig: "J. Smith"}}
	n := &Names{Teams: map[string]TeamName{}, Players: map[string]string{}}
	s := Snapshot{Events: []Event{{Kind: "sub", PID: 9, Player: "Enzo Fernandez", AID: 0, Assist: "N. O'Reilly"}, {Kind: "sub", PID: 1, Player: "E. Fernandez", Assist: "Q. Newman"}, {Kind: "yellow", PID: 77, Player: "J. Smith"}}}
	e.seat(&s, n)
	if ev := s.Events[0]; ev.PID != 1 || ev.AID != 307123 {
		t.Fatalf("%+v", ev)
	}
	if ev := s.Events[1]; ev.AID < 1_500_000_000 || e.findPlayer(0, ev.AID) == nil || e.findPlayer(0, ev.AID).Name != "Q. Newman" {
		t.Fatalf("%+v", ev)
	}
	if s.Events[2].PID != 77 { // 같은 이름이 둘이면 그대로 둔다
		t.Fatalf("%+v", s.Events[2])
	}
}

func TestMascot(t *testing.T) {
	a := newApp(t.TempDir(), "http://127.0.0.1:1")
	post := func(b []byte) int {
		j, _ := json.Marshal(map[string][]byte{"png": b})
		w := httptest.NewRecorder()
		a.mascotSet(w, httptest.NewRequest("POST", "/api/mascot", bytes.NewReader(j)))
		return w.Code
	}
	var ok bytes.Buffer
	png.Encode(&ok, image.NewRGBA(image.Rect(0, 0, 40, 60)))
	if post([]byte("<svg>")) != 400 || a.mascotNow() != "" {
		t.Fatal("그림이 아닌 것을 받았다")
	}
	if post(ok.Bytes()) != 200 || a.mascotNow() == "" {
		t.Fatal("그림을 받지 못했다")
	}
	id := a.mascotNow()
	b := newApp(a.dir, "http://127.0.0.1:1")
	if b.mascotNow() != id {
		t.Fatal("다시 켜면 사라진다")
	}
	if post(nil) != 200 || a.mascotNow() != "" {
		t.Fatal("그림이 빠지지 않는다")
	}
}

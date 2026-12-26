package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUKTime(t *testing.T) {
	for _, x := range [][3]string{{"2026-12-26", "12:30", "2026-12-26T12:30"}, {"2026-08-21", "20:00", "2026-08-21T19:00"}, {"2026-10-24", "15:00", "2026-10-24T14:00"}, {"2026-10-25", "14:00", "2026-10-25T14:00"}, {"2027-03-27", "15:00", "2027-03-27T15:00"}, {"2027-03-28", "14:00", "2027-03-28T13:00"}, {"2027-05-30", "16:00", "2027-05-30T15:00"}} {
		g, err := ukTime(x[0], x[1])
		if err != nil || g.Format("2006-01-02T15:04") != x[2] {
			t.Error(x, g, err)
		}
	}
}

func TestScheduleFile(t *testing.T) {
	s := &Schedule{lg: leagues[0]}
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	rows := s.rows(now)
	if len(rows) != 380 {
		t.Fatal(len(rows))
	}
	per := map[int]int{}
	for _, r := range rows {
		per[r.Round]++
		for _, o := range r.orig {
			if kitFile.Teams[o].Home == nil || eplID[o] == 0 {
				t.Fatal("팀을 찾지 못했다", o)
			}
		}
		if r.Round == 17 && (r.Unset || r.Status != "NS") || r.Round == 25 && !r.Unset || r.Round == 38 && r.Unset || r.Round <= 5 && (r.Status != "FT" || r.Score == nil) || r.Round == 12 && r.Status != "PAST" {
			t.Error(r)
		}
	}
	if len(per) != 38 {
		t.Error(per)
	}
	for _, r := range rows {
		if r.Key == "Newcastle|Manchester City" && time.UnixMilli(r.Kick).UTC().Format("01-02 15:04") != "12-26 20:00" {
			t.Error(r)
		}
	}
}

// 무료 키처럼 경기 번호 조회를 막아 둔 서버로, 고르기부터 라인업까지 따라간다
func TestEplPickLink(t *testing.T) {
	kick := time.Now().Add(40 * time.Minute).Truncate(time.Minute)
	uk := kick.UTC()
	if g, _ := ukTime(uk.Format("2006-01-02"), uk.Format("15:04")); !g.Equal(uk) {
		uk = uk.Add(time.Hour)
	}
	calls := map[string]int{}
	date, blockID := "", true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "epl.json") {
			ms := []string{}
			for i := 0; i < 120; i++ {
				ms = append(ms, fmt.Sprintf(`{"round":"Matchday %d","date":"2027-05-%02d","time":"15:00","team1":"Home %d FC","team2":"Away FC"}`, i/10+20, i/10+1, i))
			}
			ms = append(ms, fmt.Sprintf(`{"round":"Matchday 17","date":%q,"time":%q,"team1":"Newcastle United FC","team2":"Manchester City FC"},{"round":"Matchday 1","date":"2026-08-22","time":"15:00","team1":"Arsenal FC","team2":"Everton FC","score":[2,1]},{"round":"Matchday 1","date":"2026-08-22","time":"15:00","team1":"Chelsea FC","team2":"Everton FC","score":{"ht":[0,0],"ft":[1,1]}},{"round":"Matchday 1","date":"2026-08-22","time":"15:00","team1":"Leeds United FC","team2":"Everton FC","score":"-"}`, uk.Format("2006-01-02"), uk.Format("15:04")))
			w.Write([]byte(`{"matches":[` + strings.Join(ms, ",") + `]}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "times.json") {
			http.NotFound(w, r)
			return
		}
		calls[r.URL.Path+"?"+map[bool]string{true: "id", false: ""}[q.Has("id")]]++
		w.Header().Set("x-ratelimit-requests-limit", "100")
		w.Header().Set("x-ratelimit-requests-remaining", "80")
		fx := fmt.Sprintf(`{"fixture":{"id":777,"timestamp":%d,"status":{"short":"NS"}},"league":{"id":39,"name":"Premier League"},"teams":{"home":{"id":34,"name":"Newcastle"},"away":{"id":50,"name":"Manchester City"}},"goals":{"home":null,"away":null}}`, kick.Unix())
		col := func(c string) string {
			return `{"player":{"primary":"` + c + `","number":"ffffff","border":"` + c + `"},"goalkeeper":{"primary":"22aa55","number":"000000","border":"22aa55"}}`
		}
		pl := func(b int) string {
			p := []string{}
			for i := 0; i < 11; i++ {
				p = append(p, fmt.Sprintf(`{"player":{"id":%d,"name":"P%d","number":%d,"grid":"1:1"}}`, b+i, b+i, i+1))
			}
			return strings.Join(p, ",")
		}
		body := "[]"
		switch {
		case q.Has("id"):
			if blockID {
				w.Write([]byte(`{"errors":{"plan":"Free plans do not have access to this season"},"response":[]}`))
				return
			}
			body = "[" + fx + "]"
		case r.URL.Path == "/fixtures":
			if q.Get("date") == date || date == "" {
				body = "[" + fx + "]"
			}
		case r.URL.Path == "/fixtures/lineups":
			body = `[{"team":{"id":34,"colors":` + col("111111") + `},"formation":"4-3-3","startXI":[` + pl(1) + `],"substitutes":[]},{"team":{"id":50,"colors":` + col("eeeeee") + `},"formation":"4-3-3","startXI":[` + pl(50) + `],"substitutes":[]}]`
		}
		w.Write([]byte(`{"errors":[],"response":` + body + `}`))
	}))
	defer srv.Close()
	a := newApp(t.TempDir(), srv.URL)
	a.eplURL = srv.URL + "/"
	h := a.handler()
	list := func() (out struct {
		Now      int
		Selected string
		Rows     []eplRow
	}) {
		r := httptest.NewRequest("GET", "http://localhost:7780/api/epl", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		return
	}
	key := "Newcastle|Manchester City"
	l := list()
	got := map[string]*[2]int{}
	for _, r := range l.Rows {
		got[r.Key] = r.Score
	}
	if a.Scheds[0].At == 0 || got["Arsenal|Everton"] == nil || *got["Arsenal|Everton"] != [2]int{2, 1} || got["Chelsea|Everton"] == nil || got["Leeds|Everton"] != nil {
		t.Fatal("인터넷에서 받은 일정", a.Scheds[0].At, got["Arsenal|Everton"])
	}
	if l.Now != 17 || len(calls) != 0 {
		t.Fatal(l.Now, calls)
	}
	// 키가 없어도 팀, 시각, 유니폼이 들어간다
	if err := a.run(Cmd{Cmd: "epl", S: key}); err != nil {
		t.Fatal(err)
	}
	m := &a.E.M
	if m.Mode != "manual" || m.Teams[0].Name != "뉴캐슬" || m.Teams[1].Short != "맨시티" || m.Kickoff != kick.UnixMilli() || m.Teams[0].KitVar != "home" || m.Teams[1].Kit == nil || a.eplLink(time.Minute) {
		t.Fatal(m.Teams[0].Name, m.Teams[1].Short, m.Kickoff, kick.UnixMilli())
	}
	if g := list(); g.Selected != key {
		t.Fatal(g.Selected)
	}
	// 고른 뒤에 바꾼 이름과 유니폼은 연결해도 남는다
	if a.run(Cmd{Cmd: "team", Side: 0, Team: &Team{Name: "까치", Short: "까치", Color: m.Teams[0].Color}}) != nil || a.run(Cmd{Cmd: "kit", Side: 0, S: "third"}) != nil {
		t.Fatal()
	}
	a.Cfg.Key, a.API.Key = "k", "k"
	if !a.eplLink(time.Minute) || m.Mode != "api" || m.FixtureID != 777 || m.Teams[0].Name != "까치" {
		t.Fatal(m.Mode, m.FixtureID, m.Teams[0].Name)
	}
	if g := list(); g.Selected != key {
		t.Fatal(g.Selected)
	}
	for i := 0; i < 3; i++ {
		fx, err := a.API.fixture(777)
		if err != nil {
			t.Fatal(err)
		}
		a.E.apply(convert(fx), a.Names, "scorer")
	}
	if len(m.Teams[0].XI) != 11 || m.Teams[0].Name != "까치" || m.Teams[0].KitVar != "third" || m.Teams[1].KitVar != "third" || m.Teams[1].KitHow != "data" || m.Status != "NS" {
		t.Fatal(len(m.Teams[0].XI), m.Teams[0].Name, m.Teams[0].KitVar, m.Teams[1].KitVar, m.Teams[1].KitHow)
	}
	if calls["/fixtures?id"] != 1 || calls["/fixtures/lineups?"] != 1 || calls["/fixtures/events?"] != 0 {
		t.Fatal(calls)
	}
	if a.run(Cmd{Cmd: "epl", S: "없는|경기"}) == nil {
		t.Fatal()
	}
}

func TestOpenDay(t *testing.T) {
	c := newAPI("", "k")
	now := time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC) // 한국 26일 08:30
	for d, w := range map[string]bool{"2026-12-23": false, "2026-12-24": true, "2026-12-26": true, "2026-12-27": false} {
		if c.open(d, now) != w {
			t.Error(d)
		}
	}
	if !c.open("2026-12-27", now.Add(time.Hour)) {
		t.Error("한국시간 오전 9시부터 다음 날이 열린다")
	}
}

func TestOtherLeagues(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	es, cl := &Schedule{lg: leagues[1]}, &Schedule{lg: leagues[2]}
	find := func(s *Schedule, k string) eplRow {
		r, ok := s.find(k, now)
		if !ok {
			t.Fatal("경기가 없다", k)
		}
		return r
	}
	kick := func(r eplRow) string { return time.UnixMilli(r.Kick).UTC().Format("2006-01-02 15:04") }
	rows := es.rows(now)
	if len(rows) != 380 {
		t.Fatal(len(rows))
	}
	exact := 0
	for _, r := range append(rows, cl.rows(now)...) {
		for _, o := range r.orig {
			if teamDict[o] == "" || kitFile.Teams[o].Home == nil && o != "Sabah FA" {
				t.Fatal("팀을 찾지 못했다", o)
			}
		}
		if r.Round == 18 && !r.Unset {
			exact++
		}
	}
	if exact != 10 {
		t.Fatal("라리가 18라운드 시각", exact)
	}
	// 스페인 시각과 서머타임, 따로 넣은 시각
	if r := find(es, "es:Real Madrid|Getafe"); kick(r) != "2027-01-03 15:15" || r.Unset {
		t.Fatal(kick(r))
	}
	if r := find(es, "es:Real Madrid|Real Betis"); !r.Unset || r.Round != 21 {
		t.Fatal(r)
	}
	n := 0
	for _, m := range es.Matches {
		if m.Date == "2026-08-28" && m.Time == "21:30" {
			n++
			if r := find(es, "es:"+eplName(m.Team1)+"|"+eplName(m.Team2)); kick(r) != "2026-08-28 19:30" {
				t.Fatal(kick(r))
			}
		}
	}
	if r := find(cl, "cl:Arsenal|Sabah FA@2027-01"); kick(r) != "2027-01-27 20:00" || r.Unset || r.Round != 8 {
		t.Fatal(r)
	}
	if r := find(cl, "cl:Arsenal|Real Madrid@2026-12"); r.Status != "FT" || *r.Score != [2]int{2, 4} {
		t.Fatal(r)
	}
	// 데이터의 이름이 조금 달라도 같은 경기로 보고, 자료에 없는 토너먼트 경기는 더한다
	a := &App{dir: t.TempDir(), E: &Engine{}, Names: &Names{}, Scheds: []*Schedule{{lg: leagues[0]}, es, cl}}
	fx := func(id, lg int, h, w, round string, at string) (f apiFixture) {
		k, _ := time.Parse("2006-01-02 15:04", at)
		f.Fixture.ID, f.Fixture.Timestamp, f.Fixture.Status.Short = id, k.Unix(), "NS"
		f.League.ID, f.League.Round, f.Teams.Home.Name, f.Teams.Away.Name = lg, round, h, w
		return
	}
	before := len(cl.rows(now))
	a.eplFixes([]apiFixture{fx(1, 2, "Slovan Bratislava", "Inter Milano", "League Stage - 8", "2027-01-27 20:00"), fx(2, 2, "Bodo/Glimt", "Atletico Madrid", "League Stage - 7", "2027-01-19 17:45"),
		fx(3, 2, "Arsenal", "Real Madrid", "Round of 16", "2027-03-09 20:00"), fx(4, 2, "Lille", "Napoli", "Knockout Round Play-offs", "2027-02-16 20:00"), fx(5, 140, "Real Madrid", "Real Betis", "Regular Season - 21", "2027-01-23 20:00"), fx(6, 78, "Bayern München", "VfB Stuttgart", "Regular Season - 18", "2027-01-23 14:30")})
	if g := len(cl.rows(now)); g != before+2 {
		t.Fatal(before, g)
	}
	if r := find(cl, "cl:Slovan Bratislava|Inter@2027-01"); r.fix == nil || r.fix.ID != 1 {
		t.Fatal("이름이 다른 경기", r)
	}
	if r := find(cl, "cl:Arsenal|Real Madrid@2027-03"); r.Round != 10 || r.fix.ID != 3 {
		t.Fatal(r)
	}
	if r := find(cl, "cl:Arsenal|Real Madrid@2026-12"); r.Status != "FT" || r.fix != nil {
		t.Fatal("지난 경기가 바뀌면 안 된다", r)
	}
	if r := find(cl, "cl:Lille|Napoli@2027-02"); r.Round != 9 || leagues[2].label(9) != "플레이오프" {
		t.Fatal(r)
	}
	if r := find(es, "es:Real Madrid|Real Betis"); r.Unset || kick(r) != "2027-01-23 20:00" {
		t.Fatal(r)
	}
	if err := a.eplPick("es:Real Madrid|Getafe"); err != nil || a.E.M.League != "라리가" || a.E.M.Teams[0].Name != "레알 마드리드" || a.E.M.Teams[1].KitVar != "home" {
		t.Fatal(err, a.E.M.League, a.E.M.Teams)
	}
}

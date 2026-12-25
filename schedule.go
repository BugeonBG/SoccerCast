package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 프리미어리그 전체 일정. 누구나 쓸 수 있게 공개된 openfootball 자료(퍼블릭 도메인)를 하루 두 번까지 새로 받는다.
// API 키가 있으면 어제부터 내일까지의 경기는 API-Football 의 시각과 점수로 바로잡는다.
const eplURL = "https://raw.githubusercontent.com/openfootball/football.json/master/%d-%02d/en.1.json"
const eplLeague = 39

type ofMatch struct {
	Round string  `json:"round"`
	Date  string  `json:"date"`
	Time  string  `json:"time"`
	Team1 string  `json:"team1"`
	Team2 string  `json:"team2"`
	Score ofScore `json:"score"`
}

// 점수는 {"ht":[1,0],"ft":[2,0]} 로도, [2,0] 으로도 적혀 있다. 모르는 모양이면 비워 둔다
type ofScore []int

func (s *ofScore) UnmarshalJSON(b []byte) error {
	var l []int
	var o struct {
		FT []int `json:"ft"`
	}
	if json.Unmarshal(b, &l) != nil && json.Unmarshal(b, &o) == nil {
		l = o.FT
	}
	*s = nil
	if len(l) == 2 {
		*s = l
	}
	return nil
}

type eplFix struct {
	ID     int       `json:"id"`
	Kick   int64     `json:"kick"`
	Status string    `json:"status"`
	Min    int       `json:"min"`
	Score  [2]int    `json:"score"`
	Teams  [2]int    `json:"teams"`
	Orig   [2]string `json:"orig"`
	At     int64     `json:"at"`
}

type Schedule struct {
	Season  int               `json:"season"`
	At      int64             `json:"at"` // 마지막으로 받은 때. 0이면 프로그램에 든 일정
	Matches []ofMatch         `json:"matches"`
	Fix     map[string]eplFix `json:"fix"`

	mu   sync.Mutex
	getM sync.Mutex
	try  time.Time
}

type eplRow struct {
	Key    string    `json:"key"`
	Round  int       `json:"round"`
	Home   string    `json:"home"`
	Away   string    `json:"away"`
	Kick   int64     `json:"kick"`
	Unset  bool      `json:"unset"` // 시각이 아직 정해지지 않았다
	Status string    `json:"status"`
	Min    int       `json:"min"`
	Score  *[2]int   `json:"score"`
	Kits   [2]*Kit   `json:"kits"`
	Vars   [2]string `json:"vars"`
	orig   [2]string
	id     int
}

// 자료마다 다른 팀 이름을 API-Football 의 이름으로 맞춘다
var eplAlias = map[string]string{"Brighton & Hove Albion": "Brighton", "Coventry City": "Coventry", "Ipswich Town": "Ipswich", "Leeds United": "Leeds", "Newcastle United": "Newcastle",
	"Tottenham Hotspur": "Tottenham", "West Ham United": "West Ham", "Wolverhampton Wanderers": "Wolves", "Leicester City": "Leicester", "Luton Town": "Luton", "Sheffield United": "Sheffield Utd",
	"Birmingham City": "Birmingham", "Swansea City": "Swansea"}

func eplName(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSuffix(s, " AFC"), " FC"), "AFC "))
	if v, ok := eplAlias[s]; ok {
		return v
	}
	return s
}

func eplKey(h, a string) string { return eplName(h) + "|" + eplName(a) }

func seasonOf(t time.Time) int {
	if t.Month() >= 7 {
		return t.Year()
	}
	return t.Year() - 1
}

// 영국 시각을 바꾼다. 서머타임은 3월 마지막 일요일부터 10월 마지막 일요일까지 (모두 01:00 UTC)
func ukTime(date, clock string) (time.Time, error) {
	t, err := time.Parse("2006-01-02 15:04", date+" "+clock)
	if err != nil {
		return t, err
	}
	last := func(m time.Month) time.Time {
		d := time.Date(t.Year(), m, 31, 1, 0, 0, 0, time.UTC)
		return d.AddDate(0, 0, -int(d.Weekday()))
	}
	if u := t.Add(-time.Hour); !u.Before(last(time.March)) && u.Before(last(time.October)) {
		return u, nil
	}
	return t, nil
}

func (s *Schedule) ready(season int) {
	if s.Fix == nil {
		s.Fix = map[string]eplFix{}
	}
	if s.Season == season && len(s.Matches) > 0 {
		return
	}
	var d Schedule
	b, _ := fs.ReadFile(webFS, "web/epl.json")
	json.Unmarshal(b, &d)
	if len(s.Matches) > 0 && s.Season >= d.Season {
		return
	}
	s.At, s.Fix = 0, map[string]eplFix{}
	s.Season, s.Matches = d.Season, d.Matches // 새 시즌 자료를 받기 전에는 지난 일정이라도 보여 준다
}

// 일정을 새로 받는다. 못 받으면 가지고 있는 것을 쓴다
func (a *App) eplRefresh(maxAge time.Duration) error {
	s := &a.Sched
	s.getM.Lock()
	defer s.getM.Unlock()
	season := seasonOf(time.Now())
	s.mu.Lock()
	s.ready(season)
	old := s.Season == season && time.Since(time.UnixMilli(s.At)) < maxAge || time.Since(s.try) < 10*time.Second
	s.mu.Unlock()
	if old {
		return nil
	}
	s.try = time.Now()
	u := a.eplURL
	if u == "" {
		u = eplURL
	}
	if strings.Contains(u, "%") {
		u = fmt.Sprintf(u, season, (season+1)%100)
	}
	fail := errors.New("새 일정을 받지 못해 저장해 둔 일정을 보여 줍니다")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Get(u)
	if err != nil {
		return fail
	}
	defer res.Body.Close()
	var d struct {
		Matches []ofMatch `json:"matches"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&d) != nil || len(d.Matches) < 100 {
		return fail
	}
	s.mu.Lock()
	if s.Season != season {
		s.Fix = map[string]eplFix{}
	}
	s.Season, s.Matches, s.At = season, d.Matches, nowMs()
	s.mu.Unlock()
	a.eplSave()
	return nil
}

func (a *App) eplSave() {
	a.Sched.mu.Lock()
	defer a.Sched.mu.Unlock()
	a.save("schedule.json", &a.Sched)
}

// API 에서 받은 하루치 경기로 시각과 점수를 바로잡는다
func (a *App) eplFixes(l []apiFixture) {
	s := &a.Sched
	n := 0
	s.mu.Lock()
	s.ready(seasonOf(time.Now()))
	for _, f := range l {
		if f.League.ID != eplLeague {
			continue
		}
		el := ip(f.Fixture.Status.Elapsed)
		s.Fix[eplKey(f.Teams.Home.Name, f.Teams.Away.Name)] = eplFix{f.Fixture.ID, f.Fixture.Timestamp * 1000, mapStatus(f.Fixture.Status.Short, el), el,
			[2]int{ip(f.Goals.Home), ip(f.Goals.Away)}, [2]int{f.Teams.Home.ID, f.Teams.Away.ID}, [2]string{f.Teams.Home.Name, f.Teams.Away.Name}, nowMs()}
		n++
	}
	s.mu.Unlock()
	if n > 0 {
		a.eplSave()
	}
}

func (s *Schedule) rows(now time.Time) []eplRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready(seasonOf(now))
	same, count, last := map[string]int{}, map[string]int{}, 0
	num := func(r string) int {
		n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(r, "Matchday")))
		return n
	}
	for _, m := range s.Matches {
		same[m.Round+m.Date+m.Time]++
		count[m.Round]++
		last = max(last, num(m.Round))
	}
	out := []eplRow{}
	for _, m := range s.Matches {
		t, err := ukTime(m.Date, m.Time)
		if err != nil {
			if t, err = ukTime(m.Date, "15:00"); err != nil {
				continue
			}
			m.Time = ""
		}
		r := eplRow{Key: eplKey(m.Team1, m.Team2), Round: num(m.Round), Kick: t.UnixMilli(), Status: "NS", orig: [2]string{eplName(m.Team1), eplName(m.Team2)}}
		// 한 라운드가 통째로 같은 시각이면 중계 편성 전의 임시 시각이다. 마지막 라운드만 정말로 같이 시작한다
		r.Unset = m.Time == "" || r.Round != last && count[m.Round] >= 8 && same[m.Round+m.Date+m.Time] >= count[m.Round]-1
		if len(m.Score) == 2 {
			r.Status, r.Score = "FT", &[2]int{m.Score[0], m.Score[1]}
		}
		if f, ok := s.Fix[r.Key]; ok {
			r.id, r.Kick, r.Unset, r.orig = f.ID, f.Kick, false, f.Orig
			live := f.Status != "NS" && f.Status != "FT" && f.Status != "PST" && f.Status != "CANC"
			if f.Status == "FT" || live && nowMs()-f.At < 10*60*1000 {
				r.Status, r.Min, r.Score = f.Status, f.Min, &[2]int{f.Score[0], f.Score[1]}
			} else if f.Status == "PST" || f.Status == "CANC" {
				r.Status = f.Status
			}
		}
		if r.Status == "NS" { // 받은 결과가 없으면 시각으로 짐작한다
			gap := now.Sub(time.UnixMilli(r.Kick))
			if gap > 150*time.Minute && !r.Unset || gap > 72*time.Hour {
				r.Status = "PAST"
			} else if gap >= 0 && !r.Unset {
				r.Status = "LIVE"
			}
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Kick < out[j].Kick })
	return out
}

func kstDay(ms int64) string {
	return time.UnixMilli(ms).In(time.FixedZone("KST", 9*3600)).Format("2006-01-02")
}

// 오늘과 내일 사이에 볼 경기가 있으면 정확한 시각과 경기 번호를 받아 둔다
func (a *App) eplToday(maxAge time.Duration) {
	if a.API.Key == "" {
		return
	}
	now := time.Now()
	days := map[string]bool{}
	for _, r := range a.Sched.rows(now) {
		d := time.UnixMilli(r.Kick).Sub(now)
		if r.Status == "FT" || r.Status == "PAST" {
			continue
		}
		if r.Unset && d < 96*time.Hour && d > -72*time.Hour {
			days[kstDay(now.UnixMilli())], days[kstDay(now.Add(24*time.Hour).UnixMilli())] = true, true
		} else if !r.Unset && d < 48*time.Hour {
			days[kstDay(r.Kick)] = true
		}
	}
	for d := range days {
		if a.API.open(d, now) {
			a.dayFixtures(d, maxAge)
		}
	}
}

func (a *App) eplList(w http.ResponseWriter, r *http.Request) {
	fresh := r.URL.Query().Get("fresh") == "1"
	age, day := 12*time.Hour, 30*time.Minute
	if fresh {
		age, day = 10*time.Second, 10*time.Second
	}
	note := ""
	if err := a.eplRefresh(age); err != nil {
		note = err.Error()
	}
	a.eplToday(day)
	now := time.Now()
	rows := a.Sched.rows(now)
	cur, soon := 0, int64(0)
	a.E.mu.Lock()
	sel := a.E.M.Plan
	for i := range rows {
		x := &rows[i]
		var t [2]Team
		for k := range t {
			t[k].Orig = x.orig[k]
			t[k].Name = a.Names.team(a.eplTeam(x.orig[k]), x.orig[k]).Name
		}
		x.Home, x.Away = t[0].Name, t[1].Name
		if x.id != 0 && a.E.M.FixtureID == x.id && a.E.M.Mode == "api" {
			sel = x.Key
		}
		if x.Key == sel && a.E.M.Teams[0].Kit != nil && a.E.M.Teams[1].Kit != nil {
			for k, m := range a.E.M.Teams {
				x.Kits[k], x.Vars[k] = m.Kit, m.KitVar
			}
		} else {
			g := Engine{}
			g.M.Teams = t
			g.autoKits(a.Names)
			for k, m := range g.M.Teams {
				x.Kits[k], x.Vars[k] = m.Kit, m.KitVar
			}
		}
		if (x.Status == "NS" || x.Status == "LIVE" || x.Status != "FT" && x.Min > 0) && (soon == 0 || x.Kick < soon) {
			cur, soon = x.Round, x.Kick
		}
	}
	key := a.Cfg.Key != ""
	a.E.mu.Unlock()
	a.Sched.mu.Lock()
	season, at := a.Sched.Season, a.Sched.At
	a.Sched.mu.Unlock()
	reply(w, map[string]any{"season": fmt.Sprintf("%d-%02d", season, (season+1)%100), "at": at, "note": note, "now": cur, "rows": rows, "selected": sel, "hasKey": key}, nil)
}

// 바로잡은 자료에 있는 팀 번호. 없으면 0
func (a *App) eplTeam(orig string) int { return eplID[orig] }

var eplID = map[string]int{"Manchester United": 33, "Newcastle": 34, "Bournemouth": 35, "Fulham": 36, "Wolves": 39, "Liverpool": 40, "Arsenal": 42, "Burnley": 44, "Everton": 45, "Leicester": 46,
	"Tottenham": 47, "West Ham": 48, "Chelsea": 49, "Manchester City": 50, "Brighton": 51, "Crystal Palace": 52, "Brentford": 55, "Ipswich": 57, "Leeds": 63, "Hull City": 64, "Nottingham Forest": 65, "Aston Villa": 66, "Sunderland": 746, "Coventry": 1346}

// 일정에서 고른 경기를 준비한다. 데이터가 열리기 전이라도 팀, 시각, 유니폼을 채우고, 열리면 저절로 연결한다
func (a *App) eplPick(key string) error {
	for _, r := range a.Sched.rows(time.Now()) {
		if r.Key != key {
			continue
		}
		e := a.E
		e.newGame(newMatch())
		m := &e.M
		m.Plan, m.League = key, "프리미어리그"
		if !r.Unset {
			m.Kickoff = r.Kick
		}
		for i := range m.Teams {
			t := &m.Teams[i]
			t.ID, t.Orig = a.eplTeam(r.orig[i]), r.orig[i]
			n := a.Names.team(t.ID, t.Orig)
			t.Name, t.Short = n.Name, n.Short
			if n.Color != "" {
				t.Color = n.Color
			}
		}
		e.F = Feed{}
		e.autoKits(a.Names)
		return nil
	}
	return errors.New("일정에서 경기를 찾지 못했습니다. 일정을 새로 받아 보세요")
}

// 골라 둔 경기가 데이터에 올라왔으면 연결한다. 직접 고친 이름과 유니폼은 그대로 둔다
func (a *App) eplLink(maxAge time.Duration) bool {
	a.E.mu.Lock()
	key, kick, mode := a.E.M.Plan, a.E.M.Kickoff, a.E.M.Mode
	a.E.mu.Unlock()
	if key == "" || mode != "manual" || a.API.Key == "" {
		return false
	}
	now := time.Now()
	if kick == 0 { // 시각이 정해졌는지 본다
		for _, r := range a.Sched.rows(now) {
			if r.Key == key && !r.Unset {
				kick = r.Kick
			}
		}
	}
	if kick == 0 {
		a.eplToday(maxAge)
	} else if d := time.UnixMilli(kick).Sub(now); d > 48*time.Hour || d < -4*time.Hour || !a.API.open(kstDay(kick), now) {
		return false
	} else if a.dayFixtures(kstDay(kick), maxAge) != nil {
		return false
	}
	a.Sched.mu.Lock()
	f, ok := a.Sched.Fix[key]
	a.Sched.mu.Unlock()
	if !ok || f.ID == 0 {
		return false
	}
	a.E.mu.Lock()
	m := &a.E.M
	if m.Plan != key || m.Mode != "manual" {
		a.E.mu.Unlock()
		return false
	}
	m.Mode, m.FixtureID, m.Kickoff, m.Synced, m.APIStatus = "api", f.ID, f.Kick, true, "NS"
	for i := range m.Teams {
		m.Teams[i].ID, m.Teams[i].Orig = f.Teams[i], f.Orig[i]
	}
	a.E.F = Feed{State: "wait"}
	a.E.mu.Unlock()
	a.changed()
	a.feed.poke()
	return true
}

func (a *App) eplLoop() {
	for {
		a.E.mu.Lock()
		left := time.UnixMilli(a.E.M.Kickoff).Sub(time.Now())
		a.E.mu.Unlock()
		age := 20 * time.Minute
		if left > 3*time.Hour { // 아직 멀었으면 횟수를 아낀다
			age = 3 * time.Hour
		}
		a.eplLink(age)
		time.Sleep(time.Minute)
	}
}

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

// 리그 일정. 누구나 쓸 수 있게 공개된 openfootball 자료(퍼블릭 도메인)를 하루 두 번까지 새로 받는다.
// 거기에 없는 챔피언스리그와 라리가의 확정 시각은 이 프로그램의 저장소에 둔 파일을 받는다.
// API 키가 있으면 어제부터 내일까지의 경기는 API-Football 의 시각과 점수로 바로잡는다.
type league struct {
	code string // 주소와 경기 이름 앞에 붙는다
	id   int    // API-Football 의 리그 번호
	name string
	file string // 프로그램에 넣어 둔 일정
	save string
	url  string
	east int // 영국보다 몇 시간 빠른 시각으로 적혀 있는지
	cup  bool
	min  int // 이보다 적으면 잘못 받은 것이다
}

const ofBase = "https://raw.githubusercontent.com/openfootball/football.json/master/%d-%02d/"

var leagues = []*league{
	{code: "en", id: 39, name: "프리미어리그", file: "epl.json", save: "schedule.json", url: ofBase + "en.1.json", min: 100},
	{code: "es", id: 140, name: "라리가", file: "es.json", save: "schedule-es.json", url: ofBase + "es.1.json", east: 1, min: 100},
	{code: "cl", id: 2, name: "UEFA 챔피언스리그", file: "cl.json", save: "schedule-cl.json", cup: true, min: 10},
}

func ownBase() string {
	if repo == "" {
		return ""
	}
	return "https://raw.githubusercontent.com/" + repo + "/main/web/"
}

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
	Round  int       `json:"round,omitempty"`
}

type Schedule struct {
	Season  int               `json:"season"`
	At      int64             `json:"at"` // 마지막으로 받은 때. 0이면 프로그램에 든 일정
	Matches []ofMatch         `json:"matches"`
	Fix     map[string]eplFix `json:"fix"`
	Times   map[string]string `json:"times,omitempty"` // 일정 자료에 시각이 없는 경기의 확정 시각 (UTC)

	lg   *league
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
	fix    *eplFix
}

// 자료마다 다른 팀 이름을 API-Football 의 이름으로 맞춘다
var eplAlias = map[string]string{"Brighton & Hove Albion": "Brighton", "Coventry City": "Coventry", "Ipswich Town": "Ipswich", "Leeds United": "Leeds", "Newcastle United": "Newcastle",
	"Tottenham Hotspur": "Tottenham", "West Ham United": "West Ham", "Wolverhampton Wanderers": "Wolves", "Leicester City": "Leicester", "Luton Town": "Luton", "Sheffield United": "Sheffield Utd",
	"Birmingham City": "Birmingham", "Swansea City": "Swansea",
	"Club Atlético de Madrid": "Atletico Madrid", "Deportivo Alavés": "Alaves", "RC Celta de Vigo": "Celta Vigo", "RC Deportivo La Coruña": "Deportivo La Coruna", "Deportivo La Coruña": "Deportivo La Coruna",
	"RCD Espanyol de Barcelona": "Espanyol", "Rayo Vallecano de Madrid": "Rayo Vallecano", "Real Betis Balompié": "Real Betis", "Real Racing Club de Santander": "Racing Santander", "Racing Club de Santander": "Racing Santander",
	"Real Sociedad de Fútbol": "Real Sociedad", "RCD Mallorca": "Mallorca", "Real Oviedo": "Oviedo", "UD Las Palmas": "Las Palmas", "CD Leganés": "Leganes", "Real Valladolid CF": "Valladolid", "UD Almería": "Almeria",
	"Bayern Munich": "Bayern München", "Inter Milan": "Inter", "Internazionale": "Inter", "Roma": "AS Roma", "Paris Saint-Germain": "Paris Saint Germain", "Porto": "FC Porto", "Club Brugge": "Club Brugge KV",
	"Fenerbahce": "Fenerbahçe", "Slavia Prague": "Slavia Praha", "AEK Athens": "AEK Athens FC", "AEK": "AEK Athens FC", "Bodø/Glimt": "Bodo/Glimt", "FK Bodø/Glimt": "Bodo/Glimt", "Bodo Glimt": "Bodo/Glimt", "Lask Linz": "LASK Linz", "LASK": "LASK Linz",
	"Sabah": "Sabah FA", "Sabah FK": "Sabah FA", "PSV": "PSV Eindhoven", "FK Shakhtar Donetsk": "Shakhtar Donetsk", "ŠK Slovan Bratislava": "Slovan Bratislava", "Viking FK": "Viking", "RC Lens": "Lens"}

// 악센트와 글자 크기, 앞뒤에 붙는 FC 따위를 뺀 이름
func foldName(s string) string {
	s = strings.NewReplacer("á", "a", "à", "a", "é", "e", "í", "i", "ó", "o", "ö", "o", "ø", "o", "ú", "u", "ü", "u", "ñ", "n", "ç", "c", "š", "s", "ş", "s", "-", " ", "/", " ", ".", " ").Replace(strings.ToLower(s))
	out := []string{}
	for _, w := range strings.Fields(s) {
		switch w {
		case "fc", "cf", "afc", "cd", "ca", "ud", "fk", "sk", "sc", "kv":
			continue
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

var nameIndex = func() map[string]string {
	x := map[string]string{}
	for k := range kitFile.Teams {
		x[foldName(k)] = k
	}
	for k, v := range eplAlias {
		x[foldName(k)] = v
	}
	return x
}()

func eplName(s string) string {
	s = strings.TrimSpace(s)
	if v, ok := nameIndex[foldName(s)]; ok {
		return v
	}
	if _, ok := teamDict[s]; ok {
		return s
	}
	t := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s, " AFC"), " FC"), " CF"), "AFC ")
	return t
}

func (l *league) key(h, a string, kick int64) string {
	k := eplName(h) + "|" + eplName(a)
	if l.code == "en" {
		return k
	}
	if l.cup { // 토너먼트에서 같은 팀끼리 또 만날 수 있다
		k += "@" + kstDay(kick)[:7]
	}
	return l.code + ":" + k
}

func (a *App) sched(code string) *Schedule {
	for _, s := range a.Scheds {
		if s.lg.code == code {
			return s
		}
	}
	return a.Scheds[0]
}

// 경기 이름으로 어느 리그의 일정인지 찾는다
func (a *App) schedOf(key string) *Schedule {
	c, _, ok := strings.Cut(key, ":")
	if !ok {
		c = "en"
	}
	return a.sched(c)
}

func (a *App) loadScheds() {
	for _, l := range leagues {
		s := &Schedule{lg: l}
		a.load(l.save, s)
		a.Scheds = append(a.Scheds, s)
	}
}

// 챔피언스리그의 단계. 리그 페이즈 8경기 뒤로 이어 센다
var cupRounds = map[int]string{9: "플레이오프", 10: "16강", 11: "8강", 12: "준결승", 13: "결승"}

func (l *league) round(r string, at time.Time) int {
	t := strings.ToLower(r)
	if l.cup {
		switch {
		case strings.Contains(t, "qualif"):
			return 0
		case strings.Contains(t, "of 16"):
			return 10
		case strings.Contains(t, "quarter"):
			return 11
		case strings.Contains(t, "semi"):
			return 12
		case t == "final":
			return 13
		case strings.Contains(t, "play"):
			if m := at.Month(); m >= time.July { // 여름의 플레이오프는 예선이다
				return 0
			}
			return 9
		}
	}
	i := len(t)
	for i > 0 && t[i-1] >= '0' && t[i-1] <= '9' {
		i--
	}
	n, _ := strconv.Atoi(t[i:])
	return n
}

func (l *league) label(n int) string {
	if !l.cup {
		return strconv.Itoa(n) + "라운드"
	}
	if v, ok := cupRounds[n]; ok {
		return v
	}
	return "리그 페이즈 " + strconv.Itoa(n) + "차전"
}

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
	if s.Season == season && len(s.Matches) > 0 && s.Times != nil {
		return
	}
	var d Schedule
	b, _ := fs.ReadFile(webFS, "web/"+s.lg.file)
	json.Unmarshal(b, &d)
	if len(s.Matches) == 0 || s.Season < d.Season {
		s.At, s.Fix = 0, map[string]eplFix{}
		s.Season, s.Matches = d.Season, d.Matches // 새 시즌 자료를 받기 전에는 지난 일정이라도 보여 준다
	}
	if s.Times == nil {
		b, _ = fs.ReadFile(webFS, "web/times.json")
		s.Times = parseTimes(b, s.lg.code, s.Season)
	}
}

func parseTimes(b []byte, code string, season int) map[string]string {
	var raw map[string]json.RawMessage
	out := map[string]string{}
	y := 0
	if json.Unmarshal(b, &raw) == nil && json.Unmarshal(raw["season"], &y) == nil && y == season {
		json.Unmarshal(raw[code], &out)
	}
	if out == nil {
		out = map[string]string{}
	}
	return out
}

func getFile(u string) ([]byte, error) {
	res, err := (&http.Client{Timeout: 10 * time.Second}).Get(u)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 4<<20))
}

// 일정을 새로 받는다. 못 받으면 가지고 있는 것을 쓴다
func (a *App) eplRefresh(s *Schedule, maxAge time.Duration) error {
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
	own, u := ownBase(), s.lg.url
	if a.eplURL != "" {
		own, u = a.eplURL, ""
	}
	if u == "" {
		if own == "" {
			return nil
		}
		u = own + s.lg.file
	} else {
		u = fmt.Sprintf(u, season, (season+1)%100)
	}
	fail := errors.New("새 일정을 받지 못해 저장해 둔 일정을 보여 줍니다")
	b, err := getFile(u)
	if err != nil {
		return fail
	}
	var d struct {
		Season  int       `json:"season"`
		Matches []ofMatch `json:"matches"`
	}
	if json.Unmarshal(b, &d) != nil || len(d.Matches) < s.lg.min || d.Season != 0 && d.Season != season {
		return fail
	}
	var times map[string]string
	if own != "" && !s.lg.cup {
		if b, err := getFile(own + "times.json"); err == nil {
			times = parseTimes(b, s.lg.code, season)
		}
	}
	s.mu.Lock()
	if s.Season != season {
		s.Fix, s.Times = map[string]eplFix{}, map[string]string{}
	}
	if times != nil {
		s.Times = times
	}
	s.Season, s.Matches, s.At = season, d.Matches, nowMs()
	s.mu.Unlock()
	a.eplSave(s)
	return nil
}

func (a *App) eplSave(s *Schedule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a.save(s.lg.save, s)
}

// API 에서 받은 하루치 경기로 시각과 점수를 바로잡는다
func (a *App) eplFixes(l []apiFixture) {
	for _, s := range a.Scheds {
		n := 0
		s.mu.Lock()
		s.ready(seasonOf(time.Now()))
		for _, f := range l {
			if f.League.ID != s.lg.id {
				continue
			}
			el, kick := ip(f.Fixture.Status.Elapsed), f.Fixture.Timestamp*1000
			s.Fix[s.lg.key(f.Teams.Home.Name, f.Teams.Away.Name, kick)] = eplFix{ID: f.Fixture.ID, Kick: kick, Status: mapStatus(f.Fixture.Status.Short, el), Min: el,
				Score: [2]int{ip(f.Goals.Home), ip(f.Goals.Away)}, Teams: [2]int{f.Teams.Home.ID, f.Teams.Away.ID}, Orig: [2]string{f.Teams.Home.Name, f.Teams.Away.Name}, At: nowMs(), Round: s.lg.round(f.League.Round, time.UnixMilli(kick))}
			n++
		}
		s.mu.Unlock()
		if n > 0 {
			a.eplSave(s)
		}
	}
}

func (s *Schedule) rows(now time.Time) []eplRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready(seasonOf(now))
	lg := s.lg
	same, count, last := map[string]int{}, map[string]int{}, 0
	for _, m := range s.Matches {
		same[m.Round+m.Date+m.Time]++
		count[m.Round]++
		last = max(last, lg.round(m.Round, now))
	}
	when := func(m ofMatch) (time.Time, bool, error) {
		if t, err := ukTime(m.Date, m.Time); err == nil {
			return t.Add(-time.Duration(lg.east) * time.Hour), true, nil
		}
		t, err := ukTime(m.Date, "12:00")
		return t, false, err
	}
	out, used := []eplRow{}, map[string]bool{}
	for _, m := range s.Matches {
		t, has, err := when(m)
		if err != nil {
			continue
		}
		o := [2]string{eplName(m.Team1), eplName(m.Team2)}
		r := eplRow{Key: lg.key(o[0], o[1], t.UnixMilli()), Round: lg.round(m.Round, t), Kick: t.UnixMilli(), Status: "NS", orig: o}
		// 한 라운드가 통째로 같은 시각이면 중계 편성 전의 임시 시각이다. 마지막 라운드만 정말로 같이 시작한다
		r.Unset = !has || !lg.cup && r.Round != last && count[m.Round] >= 8 && same[m.Round+m.Date+m.Time] >= count[m.Round]-1
		if r.Unset {
			if t, err := time.Parse("2006-01-02T15:04", s.Times[o[0]+"|"+o[1]]); err == nil {
				r.Kick, r.Unset = t.UnixMilli(), false
			}
		}
		if len(m.Score) == 2 {
			r.Status, r.Score = "FT", &[2]int{m.Score[0], m.Score[1]}
		}
		fk := r.Key
		f, ok := s.Fix[fk]
		if !ok { // 이름이 조금 다르게 적혀 있어도, 같은 날 한 팀은 한 경기만 한다
			for k, v := range s.Fix {
				if d := v.Kick - r.Kick; d < 36*3600*1000 && d > -36*3600*1000 && (eplName(v.Orig[0]) == o[0] || eplName(v.Orig[1]) == o[1]) {
					fk, f, ok = k, v, true
				}
			}
		}
		if ok {
			used[fk] = true
			r.use(f)
		}
		out = append(out, r)
	}
	if lg.cup { // 자료에 아직 없는 토너먼트 경기도 데이터에 올라오면 보여 준다
		for k, f := range s.Fix {
			if !used[k] && f.Round > 0 {
				r := eplRow{Key: k, Round: f.Round, Status: "NS"}
				r.use(f)
				out = append(out, r)
			}
		}
	}
	for i := range out {
		r := &out[i]
		if r.Status == "NS" { // 받은 결과가 없으면 시각으로 짐작한다
			gap := now.Sub(time.UnixMilli(r.Kick))
			if gap > 150*time.Minute && !r.Unset || gap > 72*time.Hour {
				r.Status = "PAST"
			} else if gap >= 0 && !r.Unset {
				r.Status = "LIVE"
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kick != out[j].Kick {
			return out[i].Kick < out[j].Kick
		}
		return lg.cup && out[i].Key < out[j].Key
	})
	return out
}

func (r *eplRow) use(f eplFix) {
	r.fix, r.Kick, r.Unset, r.orig = &f, f.Kick, false, f.Orig
	live := f.Status != "NS" && f.Status != "FT" && f.Status != "PST" && f.Status != "CANC"
	if f.Status == "FT" || live && nowMs()-f.At < 10*60*1000 {
		r.Status, r.Min, r.Score = f.Status, f.Min, &[2]int{f.Score[0], f.Score[1]}
	} else if f.Status == "PST" || f.Status == "CANC" {
		r.Status = f.Status
	}
}

func (s *Schedule) find(key string, now time.Time) (eplRow, bool) {
	for _, r := range s.rows(now) {
		if r.Key == key {
			return r, true
		}
	}
	return eplRow{}, false
}

func kstDay(ms int64) string {
	return time.UnixMilli(ms).In(time.FixedZone("KST", 9*3600)).Format("2006-01-02")
}

// 오늘과 내일 사이에 볼 경기가 있으면 정확한 시각과 경기 번호를 받아 둔다
func (a *App) eplToday(s *Schedule, maxAge time.Duration) {
	if a.API.Key == "" {
		return
	}
	now := time.Now()
	days := map[string]bool{}
	for _, r := range s.rows(now) {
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
	s, note := a.sched(r.URL.Query().Get("l")), ""
	if err := a.eplRefresh(s, age); err != nil {
		note = err.Error()
	}
	a.eplToday(s, day)
	now := time.Now()
	rows := s.rows(now)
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
		if x.fix != nil && a.E.M.FixtureID == x.fix.ID && a.E.M.Mode == "api" {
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
	s.mu.Lock()
	season, at := s.Season, s.At
	s.mu.Unlock()
	type rl struct {
		N     int    `json:"n"`
		Label string `json:"label"`
	}
	rounds, seen := []rl{}, map[int]bool{}
	for _, x := range rows {
		if !seen[x.Round] {
			seen[x.Round] = true
			rounds = append(rounds, rl{x.Round, s.lg.label(x.Round)})
		}
	}
	sort.Slice(rounds, func(i, j int) bool { return rounds[i].N < rounds[j].N })
	reply(w, map[string]any{"season": fmt.Sprintf("%d-%02d", season, (season+1)%100), "at": at, "note": note, "now": cur, "league": s.lg.code, "name": s.lg.name, "rounds": rounds, "rows": rows, "selected": sel, "hasKey": key}, nil)
}

// 바로잡은 자료에 있는 팀 번호. 없으면 0
func (a *App) eplTeam(orig string) int { return eplID[orig] }

var eplID = map[string]int{"Manchester United": 33, "Newcastle": 34, "Bournemouth": 35, "Fulham": 36, "Wolves": 39, "Liverpool": 40, "Arsenal": 42, "Burnley": 44, "Everton": 45, "Leicester": 46,
	"Tottenham": 47, "West Ham": 48, "Chelsea": 49, "Manchester City": 50, "Brighton": 51, "Crystal Palace": 52, "Brentford": 55, "Ipswich": 57, "Leeds": 63, "Hull City": 64, "Nottingham Forest": 65, "Aston Villa": 66, "Sunderland": 746, "Coventry": 1346}

// 일정에서 고른 경기를 준비한다. 데이터가 열리기 전이라도 팀, 시각, 유니폼을 채우고, 열리면 저절로 연결한다
func (a *App) eplPick(key string) error {
	s := a.schedOf(key)
	r, ok := s.find(key, time.Now())
	if !ok {
		return errors.New("일정에서 경기를 찾지 못했습니다. 일정을 새로 받아 보세요")
	}
	e := a.E
	e.newGame(newMatch())
	m := &e.M
	m.Plan, m.League = key, s.lg.name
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

// 골라 둔 경기가 데이터에 올라왔으면 연결한다. 직접 고친 이름과 유니폼은 그대로 둔다
func (a *App) eplLink(maxAge time.Duration) bool {
	a.E.mu.Lock()
	key, kick, mode := a.E.M.Plan, a.E.M.Kickoff, a.E.M.Mode
	a.E.mu.Unlock()
	if key == "" || mode != "manual" || a.API.Key == "" {
		return false
	}
	now, s := time.Now(), a.schedOf(key)
	if kick == 0 { // 시각이 정해졌는지 본다
		if r, ok := s.find(key, now); ok && !r.Unset {
			kick = r.Kick
		}
	}
	if kick == 0 {
		a.eplToday(s, maxAge)
	} else if d := time.UnixMilli(kick).Sub(now); d > 48*time.Hour || d < -4*time.Hour || !a.API.open(kstDay(kick), now) {
		return false
	} else if a.dayFixtures(kstDay(kick), maxAge) != nil {
		return false
	}
	r, ok := s.find(key, now)
	if !ok || r.fix == nil || r.fix.ID == 0 {
		return false
	}
	f := *r.fix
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

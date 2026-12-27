package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const apiBase = "https://v3.football.api-sports.io"

var errQuota = errors.New("오늘 쓸 수 있는 데이터 조회 횟수를 모두 썼습니다. 한국시간 오전 9시에 초기화됩니다. 그때까지는 버튼으로 직접 조작하세요")

type apiEnvelope struct {
	Errors   json.RawMessage `json:"errors"`
	Response json.RawMessage `json:"response"`
}

type apiTeam struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Logo string `json:"logo"`
}
type apiPlayerRef struct {
	ID   *int    `json:"id"`
	Name *string `json:"name"`
}
type apiEvent struct {
	Time struct {
		Elapsed int  `json:"elapsed"`
		Extra   *int `json:"extra"`
	} `json:"time"`
	Team     apiTeam      `json:"team"`
	Player   apiPlayerRef `json:"player"`
	Assist   apiPlayerRef `json:"assist"`
	Type     string       `json:"type"`
	Detail   string       `json:"detail"`
	Comments *string      `json:"comments"`
}
type apiLineupPlayer struct {
	Player struct {
		ID     *int    `json:"id"`
		Name   *string `json:"name"`
		Number *int    `json:"number"`
		Pos    *string `json:"pos"`
		Grid   *string `json:"grid"`
	} `json:"player"`
}
type apiLineup struct {
	Team struct {
		ID     int             `json:"id"`
		Colors json.RawMessage `json:"colors"`
	} `json:"team"`
	Formation   *string           `json:"formation"`
	StartXI     []apiLineupPlayer `json:"startXI"`
	Substitutes []apiLineupPlayer `json:"substitutes"`
	Coach       struct {
		Name *string `json:"name"`
	} `json:"coach"`
}
type apiFixture struct {
	Fixture struct {
		ID        int   `json:"id"`
		Timestamp int64 `json:"timestamp"`
		Status    struct {
			Short   string `json:"short"`
			Elapsed *int   `json:"elapsed"`
			Extra   *int   `json:"extra"`
		} `json:"status"`
	} `json:"fixture"`
	League struct {
		ID      int    `json:"id"`
		Name    string `json:"name"`
		Country string `json:"country"`
		Round   string `json:"round"`
	} `json:"league"`
	Teams struct {
		Home apiTeam `json:"home"`
		Away apiTeam `json:"away"`
	} `json:"teams"`
	Goals struct {
		Home *int `json:"home"`
		Away *int `json:"away"`
	} `json:"goals"`
	Score struct {
		Penalty struct {
			Home *int `json:"home"`
			Away *int `json:"away"`
		} `json:"penalty"`
	} `json:"score"`
	Events  *[]apiEvent  `json:"events"`
	Lineups *[]apiLineup `json:"lineups"`
}

type APIClient struct {
	Base      string
	Key       string
	HC        *http.Client
	mu        sync.Mutex
	Remaining int
	State     string // 키 상태: ok, bad(틀린 키), quota(오늘 횟수를 다 씀), net(서버에 못 닿음), 빈 값은 아직 모름
	Checked   int64  // 그 상태를 안 시각
	Plan      string
	Limit     int
	days      map[int]string // 경기가 들어 있던 날짜
	noID      time.Time      // 경기 번호로 조회하는 것이 막힌 때
	lineups   map[int][]apiLineup
}

func newAPI(base, key string) *APIClient {
	return &APIClient{Base: base, Key: key, HC: &http.Client{Timeout: 15 * time.Second}, Remaining: -1, Limit: -1}
}

var (
	errKey = errors.New("API 키가 올바르지 않습니다. 설정에서 키를 다시 입력하세요")
	errNet = errors.New("데이터 서버에 연결하지 못했습니다. 인터넷 연결을 확인하세요")
)

// 조회할 때마다 키가 되는지 적어 둔다. 요금제나 경기 때문에 난 오류는 키 문제가 아니다
func (c *APIClient) get(path string, q url.Values, out any) error {
	key := c.Key
	err := c.fetch(path, q, out)
	s := "ok"
	switch {
	case errors.Is(err, errKey):
		s = "bad"
	case errors.Is(err, errQuota):
		s = "quota"
	case errors.Is(err, errNet):
		s = "net"
	}
	c.mu.Lock()
	if key == c.Key {
		c.State, c.Checked = s, nowMs()
	}
	c.mu.Unlock()
	return err
}

func (c *APIClient) keyState() (state, plan string, checked int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.State, c.Plan, c.Checked
}

func (c *APIClient) fetch(path string, q url.Values, out any) error {
	req, err := http.NewRequest("GET", c.Base+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-apisports-key", c.Key)
	res, err := c.HC.Do(req)
	if err != nil {
		return errNet
	}
	defer res.Body.Close()
	c.mu.Lock()
	if v, err := strconv.Atoi(res.Header.Get("x-ratelimit-requests-remaining")); err == nil {
		c.Remaining = v
	}
	if v, err := strconv.Atoi(res.Header.Get("x-ratelimit-requests-limit")); err == nil {
		c.Limit = v
	}
	c.mu.Unlock()
	body, err := io.ReadAll(io.LimitReader(res.Body, 20<<20))
	if err != nil {
		return errors.New("데이터를 받는 중에 연결이 끊겼습니다")
	}
	switch {
	case res.StatusCode == 429:
		return errors.New("조회가 너무 잦아 잠시 막혔습니다. 곧 다시 시도합니다")
	case res.StatusCode == 401 || res.StatusCode == 403:
		return errKey
	case res.StatusCode >= 400:
		return fmt.Errorf("데이터 서버 오류입니다 (코드 %d)", res.StatusCode)
	}
	var env apiEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return errors.New("데이터 서버의 응답을 읽을 수 없습니다")
	}
	if err := apiErrors(env.Errors); err != nil {
		return err
	}
	if err := json.Unmarshal(env.Response, out); err != nil {
		return errors.New("데이터 형식이 예상과 다릅니다")
	}
	return nil
}

// errors 는 정상이면 [], 오류면 {"token":"..."} 형태로 온다
func apiErrors(raw json.RawMessage) error {
	var m map[string]string
	if json.Unmarshal(raw, &m) != nil || len(m) == 0 {
		return nil
	}
	for k, v := range m {
		switch {
		case k == "token":
			return errKey
		case k == "requests":
			return errQuota
		case k == "rateLimit":
			return errors.New("조회가 너무 잦아 잠시 막혔습니다. 곧 다시 시도합니다")
		case k == "plan":
			return planError("지금 요금제로는 이 경기를 볼 수 없습니다. 서버 안내: " + v)
		default:
			return errors.New("데이터 서버 안내: " + v)
		}
	}
	return nil
}

// 요금제 때문에 막힌 조회
type planError string

func (e planError) Error() string { return string(e) }

func (c *APIClient) account() (plan string, used, limit int, err error) {
	var r struct {
		Subscription struct {
			Plan string `json:"plan"`
		} `json:"subscription"`
		Requests struct {
			Current int `json:"current"`
			Limit   int `json:"limit_day"`
		} `json:"requests"`
	}
	if err = c.get("/status", url.Values{}, &r); err != nil {
		return
	}
	c.mu.Lock()
	c.Limit, c.Remaining, c.Plan = r.Requests.Limit, r.Requests.Limit-r.Requests.Current, r.Subscription.Plan
	c.mu.Unlock()
	return r.Subscription.Plan, r.Requests.Current, r.Requests.Limit, nil
}

func (c *APIClient) quota() (remaining, limit int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Remaining, c.Limit
}

func (c *APIClient) fixtures(date string) ([]apiFixture, error) {
	var r []apiFixture
	err := c.get("/fixtures", url.Values{"date": {date}, "timezone": {"Asia/Seoul"}}, &r)
	for _, f := range r {
		c.know(f.Fixture.ID, date)
	}
	return r, err
}

// 요금제 때문에 경기 번호로 볼 수 없으면 하루치 목록에서 찾고, 라인업과 기록은 따로 받는다
func (c *APIClient) byDay(id int, day string) (apiFixture, error) {
	l, err := c.fixtures(day)
	if err != nil {
		return apiFixture{}, err
	}
	for _, f := range l {
		if f.Fixture.ID != id {
			continue
		}
		sid := url.Values{"fixture": {strconv.Itoa(id)}}
		ev := []apiEvent{}
		if s := mapStatus(f.Fixture.Status.Short, ip(f.Fixture.Status.Elapsed)); s != "NS" && s != "PST" && s != "CANC" {
			if err := c.get("/fixtures/events", sid, &ev); err != nil {
				return f, err
			}
		}
		f.Events = &ev
		c.mu.Lock()
		lu := c.lineups[id]
		c.mu.Unlock()
		if len(lu) < 2 && time.Until(time.Unix(f.Fixture.Timestamp, 0)) < 75*time.Minute {
			if err := c.get("/fixtures/lineups", sid, &lu); err != nil {
				return f, err
			}
			c.mu.Lock()
			c.lineups[id] = lu
			c.mu.Unlock()
		}
		f.Lineups = &lu
		return f, nil
	}
	return apiFixture{}, errors.New("선택한 경기를 찾을 수 없습니다")
}

// 경기가 열리는 날짜를 알려 둔다
func (c *APIClient) know(id int, day string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.days == nil {
		c.days, c.lineups = map[int]string{}, map[int][]apiLineup{}
	}
	c.days[id] = day
}

// 무료 키는 어제부터 내일까지(UTC)만 날짜로 조회된다
func (c *APIClient) open(day string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Limit >= 1000 {
		return true
	}
	u := now.UTC()
	return day >= u.AddDate(0, 0, -1).Format("2006-01-02") && day <= u.AddDate(0, 0, 1).Format("2006-01-02")
}

func (c *APIClient) byDayOnly() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Since(c.noID) < 12*time.Hour
}

func (c *APIClient) fixture(id int) (apiFixture, error) {
	var r []apiFixture
	sid := strconv.Itoa(id)
	c.mu.Lock()
	day, blocked := c.days[id], time.Since(c.noID) < 12*time.Hour
	c.mu.Unlock()
	if day != "" && blocked {
		return c.byDay(id, day)
	}
	if err := c.get("/fixtures", url.Values{"id": {sid}}, &r); err != nil {
		var pe planError
		if day != "" && errors.As(err, &pe) {
			c.mu.Lock()
			c.noID = time.Now()
			c.mu.Unlock()
			return c.byDay(id, day)
		}
		return apiFixture{}, err
	}
	if len(r) == 0 {
		return apiFixture{}, errors.New("선택한 경기를 찾을 수 없습니다")
	}
	f := r[0]
	// 단건 조회에 기록·라인업이 함께 오지 않는 경우를 대비한다
	if f.Events == nil {
		var ev []apiEvent
		if err := c.get("/fixtures/events", url.Values{"fixture": {sid}}, &ev); err != nil {
			return f, err
		}
		f.Events = &ev
	}
	if f.Lineups == nil {
		var lu []apiLineup
		if err := c.get("/fixtures/lineups", url.Values{"fixture": {sid}}, &lu); err != nil {
			return f, err
		}
		f.Lineups = &lu
	}
	return f, nil
}

func ip(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}
func sp(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(*p)) // 이름의 따옴표를 &apos; 로 보내기도 한다
}

func mapStatus(short string, elapsed int) string {
	switch short {
	case "TBD", "NS":
		return "NS"
	case "1H", "HT", "2H", "BT", "P":
		return short
	case "LIVE":
		if elapsed > 45 {
			return "2H"
		}
		return "1H"
	case "ET":
		if elapsed > 105 {
			return "ET2"
		}
		return "ET1"
	case "FT", "AET", "PEN", "AWD", "WO":
		return "FT"
	case "SUSP", "INT":
		return "INT"
	case "PST":
		return "PST"
	case "CANC", "ABD":
		return "CANC"
	}
	return "NS"
}

func convert(f apiFixture) Snapshot {
	s := Snapshot{FixtureID: f.Fixture.ID, League: leagueName(f.League.ID, f.League.Name), Kickoff: f.Fixture.Timestamp * 1000,
		Elapsed: ip(f.Fixture.Status.Elapsed), Extra: ip(f.Fixture.Status.Extra)}
	s.Status = mapStatus(f.Fixture.Status.Short, s.Elapsed)
	s.Score = [2]int{ip(f.Goals.Home), ip(f.Goals.Away)}
	if f.Score.Penalty.Home != nil {
		s.HasPen, s.Pen = true, [2]int{ip(f.Score.Penalty.Home), ip(f.Score.Penalty.Away)}
	}
	s.Teams[0] = Team{ID: f.Teams.Home.ID, Orig: f.Teams.Home.Name, Logo: safeLogo(f.Teams.Home.Logo)}
	s.Teams[1] = Team{ID: f.Teams.Away.ID, Orig: f.Teams.Away.Name, Logo: safeLogo(f.Teams.Away.Logo)}

	side := func(teamID int) int {
		if teamID == f.Teams.Away.ID {
			return 1
		}
		return 0
	}
	belongs := map[int]int{} // 선수 → 팀
	onField := map[int]bool{}
	if f.Lineups != nil {
		for _, l := range *f.Lineups {
			i := side(l.Team.ID)
			t := &s.Teams[i]
			t.Formation, t.Coach = sp(l.Formation), sp(l.Coach.Name)
			t.Kit = lineupKit(l.Team.Colors)
			if t.Kit != nil {
				t.Color = t.Kit.Body
			}
			conv := func(in []apiLineupPlayer) []Player {
				out := []Player{}
				for _, p := range in {
					pl := Player{ID: ip(p.Player.ID), Name: sp(p.Player.Name), Num: ip(p.Player.Number), Pos: sp(p.Player.Pos)}
					fmt.Sscanf(sp(p.Player.Grid), "%d:%d", &pl.Row, &pl.Col)
					if pl.ID != 0 {
						belongs[pl.ID] = i
					}
					out = append(out, pl)
				}
				return out
			}
			t.XI, t.Bench = conv(l.StartXI), conv(l.Substitutes)
			for _, p := range t.XI {
				onField[p.ID] = true
			}
			ensureGrid(t)
		}
	}
	if f.Events == nil {
		return s
	}
	normal := [2]int{}
	for _, ev := range *f.Events {
		if ev.Type == "Goal" && ev.Detail != "Own Goal" && ev.Detail != "Missed Penalty" && !shootout(ev) {
			normal[side(ev.Team.ID)]++
		}
	}
	count := map[string]int{}
	for _, ev := range *f.Events {
		if shootout(ev) {
			continue
		}
		o := Event{Side: side(ev.Team.ID), Min: ev.Time.Elapsed, Extra: ip(ev.Time.Extra),
			PID: ip(ev.Player.ID), Player: sp(ev.Player.Name), AID: ip(ev.Assist.ID), Assist: sp(ev.Assist.Name)}
		detail := strings.ToLower(ev.Detail)
		switch strings.ToLower(ev.Type) {
		case "goal":
			switch detail {
			case "own goal":
				o.Kind, o.AID, o.Assist = "own", 0, ""
				if ps, ok := belongs[o.PID]; ok && o.PID != 0 {
					o.Side = 1 - ps
				} else if normal[o.Side]+1 > s.Score[o.Side] {
					o.Side = 1 - o.Side
				}
			case "penalty":
				o.Kind = "pen"
			case "missed penalty":
				o.Kind = "penmiss"
			default:
				o.Kind = "goal"
			}
		case "card":
			o.AID, o.Assist = 0, ""
			o.Kind = "yellow"
			if strings.Contains(detail, "red") || strings.Contains(detail, "second") {
				o.Kind = "red"
			}
		case "subst":
			o.Kind = "sub"
			// PID = 나간 선수, AID = 들어온 선수. 그라운드에 있던 쪽이 나간 선수다
			if onField[o.AID] && !onField[o.PID] {
				o.PID, o.AID, o.Player, o.Assist = o.AID, o.PID, o.Assist, o.Player
			}
			delete(onField, o.PID)
			if o.AID != 0 {
				onField[o.AID] = true
			}
		case "var":
			o.Kind, o.Note = "var", varText(ev.Detail)
			if o.Note == "" {
				continue
			}
		default:
			continue
		}
		who := strconv.Itoa(o.PID)
		if o.PID == 0 {
			who = "?" + o.Player
		}
		base := fmt.Sprintf("%s|%d|%s|%s", o.Kind, o.Side, who, o.Note)
		count[base]++
		o.Key = fmt.Sprintf("%s|%d", base, count[base])
		s.Events = append(s.Events, o)
	}
	return s
}

func shootout(ev apiEvent) bool {
	return ev.Comments != nil && strings.Contains(strings.ToLower(*ev.Comments), "shootout")
}

func varText(d string) string {
	l := strings.ToLower(d)
	switch {
	case strings.Contains(l, "goal") && strings.Contains(l, "offside"):
		return "오프사이드로 골 취소"
	case strings.Contains(l, "goal") && (strings.Contains(l, "cancel") || strings.Contains(l, "disallow")):
		return "골 취소"
	case strings.Contains(l, "goal") && strings.Contains(l, "confirm"):
		return "골 인정"
	case strings.Contains(l, "penalty") && strings.Contains(l, "cancel"):
		return "페널티킥 취소"
	case strings.Contains(l, "penalty"):
		return "페널티킥 선언"
	case strings.Contains(l, "card"):
		return "카드 판정 변경"
	}
	return "비디오 판독"
}

var hexRe = regexp.MustCompile(`^#?[0-9a-fA-F]{6}$`)

// 라인업 데이터의 색: primary 는 옷, number 는 등번호, border 는 테두리
func lineupKit(raw json.RawMessage) *Kit {
	type set struct {
		Primary string `json:"primary"`
		Number  string `json:"number"`
		Border  string `json:"border"`
	}
	var c struct {
		Player     set `json:"player"`
		Goalkeeper set `json:"goalkeeper"`
	}
	if json.Unmarshal(raw, &c) != nil || upHex(c.Player.Primary) == "" {
		return nil
	}
	k := Kit{Body: upHex(c.Player.Primary), Num: upHex(c.Player.Number), Trim: upHex(c.Player.Border), GK: upHex(c.Goalkeeper.Primary)}
	if k.Num == "" {
		return &k
	}
	k, _ = k.valid()
	return &k
}

// 구단 로고는 구단의 상표라서 쓰지 않는다. 다시 쓰려면 true 로 바꾸고 조작판의 로고 체크 칸 셋을 보이게 한다
const clubLogos = false

func safeLogo(u string) string {
	if !clubLogos {
		return ""
	}
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" || p.Host == "" {
		return ""
	}
	return p.String()
}

// 좌표가 없으면 포메이션 숫자로 자리를 만든다
func ensureGrid(t *Team) {
	ok := len(t.XI) > 0
	for _, p := range t.XI {
		if p.Row == 0 || p.Col == 0 {
			ok = false
		}
	}
	if !ok {
		gridFromFormation(t)
	}
}

func gridFromFormation(t *Team) {
	rows := []int{1}
	sum := 1
	for _, part := range strings.Split(t.Formation, "-") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n > 0 && n < 11 {
			rows = append(rows, n)
			sum += n
		}
	}
	if sum != 11 {
		rows = []int{1, 4, 4, 2}
	}
	i := 0
	for r, n := range rows {
		for c := 1; c <= n && i < len(t.XI); c++ {
			t.XI[i].Row, t.XI[i].Col = r+1, c
			i++
		}
	}
	for ; i < len(t.XI); i++ {
		t.XI[i].Row, t.XI[i].Col = len(rows), i+1
	}
}

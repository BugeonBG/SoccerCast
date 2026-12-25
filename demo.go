package main

import (
	"encoding/json"
	"fmt"
	"time"
)

const demoRate = 30 // 1분 = 2초

// 실제 API와 같은 형식의 가짜 경기. 팀과 선수는 모두 지어낸 이름이다.
type Demo struct {
	start time.Time
	now   func() time.Time
}

func (d *Demo) reset() {
	d.start = d.now().Add(4 * time.Second)
}

var demoHome = []string{"문태강", "서이준", "강도윤", "백승재", "임하람", "조은결", "남기훈", "류시온", "한지후", "오세빈", "차민혁"}
var demoAway = []string{"구본석", "표정우", "진하율", "마동건", "선우찬", "노태인", "황규민", "신유찬", "배건우", "안도현", "주시환"}
var demoHomeB = []string{"송재하", "유건", "홍석민", "도은찬", "채우림"}
var demoAwayB = []string{"엄태오", "편도진", "길현서", "석민재", "하예준"}

type demoEv struct {
	min, extra, side int
	typ, detail      string
	p, a             int
	until            int // 0보다 크면 이 분에 기록에서 사라진다 (골 취소)
}

var demoScript = []demoEv{
	{12, 0, 0, "Goal", "Normal Goal", 110, 108, 0},
	{23, 0, 1, "Card", "Yellow Card", 206, 0, 0},
	{34, 0, 1, "Goal", "Penalty", 211, 0, 0},
	{45, 2, 0, "Card", "Yellow Card", 104, 0, 0},
	{56, 0, 0, "Goal", "Normal Goal", 111, 0, 59},
	{59, 0, 0, "Var", "Goal cancelled", 111, 0, 0},
	{63, 0, 0, "subst", "Substitution 1", 109, 152, 0},
	{70, 0, 1, "subst", "Substitution 1", 210, 253, 0},
	{77, 0, 1, "Card", "Red Card", 206, 0, 0},
	{88, 0, 0, "Goal", "Normal Goal", 152, 111, 0},
}

func demoName(id int) string {
	i := id % 100
	if id >= 200 {
		if i > 50 {
			return demoAwayB[i-51]
		}
		return demoAway[i-1]
	}
	if i > 50 {
		return demoHomeB[i-51]
	}
	return demoHome[i-1]
}

func (d *Demo) fixture() apiFixture {
	type M = map[string]any
	sim := d.now().Sub(d.start).Minutes() * demoRate // 진행된 가상 분
	st, el, ex := "NS", 0, 0
	const h1, ht, h2 = 47.0, 8.0, 48.0
	switch {
	case sim < 0:
	case sim < h1:
		st, el = "1H", int(sim)+1
		if el > 45 {
			el, ex = 45, int(sim)+1-45
		}
	case sim < h1+ht:
		st, el = "HT", 45
	case sim < h1+ht+h2:
		m := 45 + int(sim-h1-ht) + 1
		st, el = "2H", m
		if m > 90 {
			el, ex = 90, m-90
		}
	default:
		st, el = "FT", 90
	}
	cur := el*100 + ex
	score := [2]int{}
	evs := []M{}
	for _, s := range demoScript {
		at := s.min*100 + s.extra
		if st == "NS" || at > cur || (s.until > 0 && s.until*100 <= cur) {
			continue
		}
		if s.typ == "Goal" {
			score[s.side]++
			if at == cur && st != "FT" { // 점수가 먼저, 득점자는 잠시 뒤에 오는 상황
				continue
			}
		}
		ev := M{"time": M{"elapsed": s.min, "extra": nil}, "team": M{"id": 9001 + s.side, "name": ""},
			"player": M{"id": s.p, "name": demoName(s.p)}, "assist": M{"id": nil, "name": nil}, "type": s.typ, "detail": s.detail, "comments": nil}
		if s.extra > 0 {
			ev["time"] = M{"elapsed": s.min, "extra": s.extra}
		}
		if s.a > 0 {
			ev["assist"] = M{"id": s.a, "name": demoName(s.a)}
		}
		evs = append(evs, ev)
	}
	squad := func(base int, rows []int, xi, bench []string, bnum []int, color, form string, team int, coach string) M {
		list, subs := []M{}, []M{}
		nums := []int{1, 2, 4, 5, 3, 6, 8, 10, 7, 9, 11}
		i := 0
		for r, n := range rows {
			for c := 1; c <= n; c++ {
				list = append(list, M{"player": M{"id": base + i + 1, "name": xi[i], "number": nums[i], "pos": "", "grid": fmt.Sprintf("%d:%d", r+1, n-c+1)}})
				i++
			}
		}
		for j, n := range bench {
			subs = append(subs, M{"player": M{"id": base + 51 + j, "name": n, "number": bnum[j], "pos": "", "grid": nil}})
		}
		return M{"team": M{"id": team, "colors": M{"player": M{"primary": color}}}, "formation": form, "startXI": list, "substitutes": subs, "coach": M{"name": coach}}
	}
	doc := M{
		"fixture": M{"id": 1, "timestamp": d.start.Unix(), "status": M{"short": st, "elapsed": el, "extra": ex}},
		"league":  M{"id": 0, "name": "연습 경기"},
		"teams":   M{"home": M{"id": 9001, "name": "한강 FC"}, "away": M{"id": 9002, "name": "북악 유나이티드"}},
		"goals":   M{"home": score[0], "away": score[1]},
		"score":   M{"penalty": M{"home": nil, "away": nil}},
		"events":  evs,
		"lineups": []M{
			squad(100, []int{1, 4, 3, 3}, demoHome, demoHomeB, []int{21, 17, 14, 23, 19}, "0b6e8f", "4-3-3", 9001, "정해솔"),
			squad(200, []int{1, 4, 2, 3, 1}, demoAway, demoAwayB, []int{31, 16, 18, 22, 27}, "e4572e", "4-2-3-1", 9002, "권무진"),
		},
	}
	b, _ := json.Marshal(doc)
	var f apiFixture
	if err := json.Unmarshal(b, &f); err != nil {
		panic(err)
	}
	return f
}

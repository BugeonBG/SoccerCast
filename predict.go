package main

import (
	"errors"
	"fmt"
)

// Prediction 은 시청자 한 명의 예측. 같은 사람이 점수와 승무패를 하나씩 낼 수 있다.
type Prediction struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // score, wdl
	H    int    `json:"h"`
	A    int    `json:"a"`
	Pick int    `json:"pick"`         // wdl: 0 홈 승, 1 원정 승, 2 무승부
	St   string `json:"st,omitempty"` // win, lose, now(지금 점수와 일치), live, out(이제 불가능)
}

type Predictions struct {
	List   []Prediction `json:"list"`
	Closed bool         `json:"closed"`
	Seq    int          `json:"seq"`
}

const maxPredictions = 2000

func (p *Predictions) add(in []Prediction) error {
	if p.Closed {
		return errors.New("예측이 마감되었습니다. 더 받으려면 '다시 받기'를 누르세요")
	}
	for _, x := range in {
		x.Name = clean(x.Name, 24)
		if x.Name == "" {
			return errors.New("닉네임이 비어 있습니다")
		}
		if !(x.Kind == "score" && x.H >= 0 && x.H <= 19 && x.A >= 0 && x.A <= 19) && !(x.Kind == "wdl" && x.Pick >= 0 && x.Pick <= 2) {
			return errors.New("예측 내용을 읽을 수 없습니다")
		}
		if x.Kind == "score" {
			x.Pick = 0
		} else {
			x.H, x.A = 0, 0
		}
		x.St = ""
		found := false
		for i := range p.List {
			if p.List[i].Name == x.Name && p.List[i].Kind == x.Kind { // 같은 사람이 다시 내면 바꾼다
				x.ID = p.List[i].ID
				p.List[i], found = x, true
			}
		}
		if !found {
			if len(p.List) >= maxPredictions {
				return errors.New("예측은 2000개까지 받을 수 있습니다")
			}
			p.Seq++
			x.ID = p.Seq
			p.List = append(p.List, x)
		}
	}
	return nil
}

func (p *Predictions) remove(id int) {
	for i := range p.List {
		if p.List[i].ID == id {
			p.List = append(p.List[:i:i], p.List[i+1:]...)
			return
		}
	}
}

func outcome(h, a int) int {
	switch {
	case h > a:
		return 0
	case a > h:
		return 1
	}
	return 2
}

// 채점은 저장하지 않고 매번 지금 점수로 다시 한다. 골이 취소돼도 따로 고칠 것이 없다.
func (p *Predictions) judged(score [2]int, status string) []Prediction {
	out := make([]Prediction, len(p.List))
	for i, x := range p.List {
		hit := x.Kind == "score" && x.H == score[0] && x.A == score[1] || x.Kind == "wdl" && x.Pick == outcome(score[0], score[1])
		switch {
		case status == "FT" && hit:
			x.St = "win"
		case status == "FT":
			x.St = "lose"
		case x.Kind == "score" && (x.H < score[0] || x.A < score[1]):
			x.St = "out"
		case hit && status != "NS":
			x.St = "now"
		default:
			x.St = "live"
		}
		out[i] = x
	}
	return out
}

func (e *Engine) announceWinners() error {
	if e.M.Status != "FT" {
		return errors.New("경기가 끝난 뒤에 발표할 수 있습니다. 끝났으면 '경기 종료'를 먼저 누르세요")
	}
	n := map[string]int{}
	for _, x := range e.P.judged(e.scores(), "FT") {
		if x.St == "win" {
			n[x.Kind]++
		}
	}
	e.V.Scene = "pred"
	e.seq++
	e.notify("alert", Alert{ID: nowMs()*100 + e.seq%100, Kind: "winners", Score: e.scores(),
		Text: fmt.Sprintf("점수 적중 %d명, 승무패 적중 %d명", n["score"], n["wdl"]), Count: n["score"] + n["wdl"]})
	return nil
}

// 끝난 경기의 예측만 새 경기로 넘어갈 때 지운다. 경기를 고르기 전에 받아 둔 예측은 남긴다.
func (e *Engine) newGame(m Match) {
	if e.M.Status == "FT" {
		e.P = Predictions{}
	}
	e.M = m
}

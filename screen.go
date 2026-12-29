package main

import "sort"

// 중계 화면에서 읽은 점수를 경기 상태에 반영한다.
// 화면 값의 '변화'만 보므로, 버튼으로 먼저 올린 골이나 데이터로 먼저 들어온 골과 겹치지 않는다.

type ScreenState struct {
	Has   bool   `json:"has"`
	Score [2]int `json:"score"`
}

func (e *Engine) screenScore(h, a int) {
	m, now := &e.M, [2]int{h, a}
	if m.Status == "P" {
		return
	}
	if e.replayScreen(now) {
		return
	}
	prev := m.Screen
	m.ScreenAt = nowMs()
	m.Screen = ScreenState{true, now}
	d := [2]int{h - prev.Score[0], a - prev.Score[1]}
	if prev.Has && d == [2]int{} {
		return
	}
	if prev.Has && abs(d[0])+abs(d[1]) == 1 {
		s := 0
		if d[1] != 0 {
			s = 1
		}
		if d[s] > 0 && e.score(s) < now[s] {
			e.manualEvent(Event{Kind: "goal", Side: s}, false)
		} else if d[s] < 0 && e.score(s) > now[s] {
			e.cancelLastGoal(s)
			e.alert("cancel", s, nil, "")
		}
		return
	}
	// 처음 연결했거나 한꺼번에 바뀌었으면 알림 없이 맞춘다
	for i := range now {
		m.Offset[i] += now[i] - e.score(i)
	}
}

func (e *Engine) lastGoal(side int) *Event {
	var last *Event
	for i := range e.M.Events {
		if ev := &e.M.Events[i]; isGoal(ev.Kind) && ev.Side == side && (last == nil || ev.At >= last.At) {
			last = ev
		}
	}
	return last
}

func (e *Engine) cancelLastGoal(side int) {
	for i := len(e.M.Events) - 1; i >= 0; i-- {
		if ev := e.M.Events[i]; isGoal(ev.Kind) && ev.Side == side {
			e.deleteEvent(ev.Key)
			return
		}
	}
	e.M.Offset[side]--
}

// 멈춘 지 얼마 안 됐는데 화면의 시계가 멈춘 때보다 뒤를 가리키면, 다음 전후반이 시작된 것이 아니라 추가시간이 아직 가고 있는 것이다
func (e *Engine) sameHalf(ms int64) bool {
	c := e.M.Clock
	return !c.Running && nowMs()-c.Anchor < 4*60_000 && ms >= c.BaseMs-15_000
}

const holdBreak = 25_000

// 데이터가 끝났다고 해도 화면의 시계가 방금까지 가고 있었으면 중계에서 끝날 때까지 기다린다. 오래 기다리지는 않는다
func (e *Engine) holdStatus(st string) bool {
	if st != "HT" && st != "FT" && st != "BT" && st != "P" {
		e.holdAt = 0
		return false
	}
	now := nowMs()
	if e.holdAt == 0 {
		e.holdAt = now
	}
	if now-e.clkSeen < holdBreak && now-e.holdAt < 5*60_000 {
		return true
	}
	e.holdAt = 0
	return false
}

// 화면의 시계는 실제로 흐르고 있을 때만 전달된다
func (e *Engine) screenClock(sec int) {
	if e.M.Rate > 1 {
		return
	}
	if e.replayClock(sec) {
		return
	}
	ms := int64(sec) * 1000
	if e.brk.from != "" && e.M.Status == e.brk.to && e.sameHalf(ms) { // 데이터가 중계보다 먼저 끝났다고 했다. 화면의 시계가 아직 가고 있으면 되돌린다
		e.setStatus(e.brk.from)
		e.M.APIStatus = ""
	}
	switch st := e.M.Status; {
	case st == "NS" && sec < 45*60:
		e.setStatus("1H")
	case st == "HT" && sec >= 45*60 && sec < 90*60 && !e.sameHalf(ms):
		e.setStatus("2H")
	case st == "BT" && sec >= 90*60 && !e.sameHalf(ms):
		e.setStatus("ET1")
	}
	start, capm := periodBase(e.M.Status)
	if capm == 0 || !e.M.Clock.Running || sec < start*60 || sec > (capm+25)*60 {
		return
	}
	e.clkSeen = nowMs()
	if d := e.elapsedMs() - ms; d > 1600 || d < -600 {
		e.setClock(ms+300, true)
		e.M.Clock.Touched = true
	}
}

func (e *Engine) setScorer(key string, in Event) bool {
	for i := range e.M.Events {
		ev := &e.M.Events[i]
		if ev.Key != key || !ev.Manual || !isGoal(ev.Kind) || !isGoal(in.Kind) {
			continue
		}
		ev.Kind, ev.PID, ev.AID, ev.Player, ev.Assist, ev.Filled = in.Kind, in.PID, in.AID, in.Player, in.Assist, false
		if p := e.findPlayer(e.playerSide(*ev), ev.PID); p != nil {
			ev.Player = p.Name
		}
		if p := e.findPlayer(e.playerSide(*ev), ev.AID); p != nil {
			ev.Assist = p.Name
		}
		if ev.Player != "" {
			e.alert("scorer", ev.Side, ev, "")
		}
		return true
	}
	return false
}

// 기록에 나온 선수의 한글 이름. 자책골은 상대 팀에서 찾는다
func (e *Engine) nameOf(n *Names, ev Event, id int, name string) string {
	return n.playerIn(e.M.Teams[e.playerSide(ev)].Orig, id, name)
}

// 득점자를 아직 모르는 골 중 가장 최근 것의 시각. 없으면 0. 10분이 지나면 포기한다.
func (e *Engine) scorerNeeded() int64 {
	at := int64(0)
	for _, ev := range e.M.Events {
		if ev.Manual && isGoal(ev.Kind) && ev.Player == "" && nowMs()-ev.At < 10*60*1000 && ev.At > at {
			at = ev.At
		}
	}
	return at
}

// 점수는 건드리지 않고 득점자만 채운다. 데이터의 점수와 골 기록 수가 우리 점수와 똑같을 때만
// 뒤에서부터 짝을 지으므로, 데이터가 늦을 때 앞 골의 득점자를 새 골에 붙이지 않는다.
func (e *Engine) fillScorers(s Snapshot, names *Names) {
	for side := 0; side < 2; side++ {
		src := []Event{}
		for _, ev := range s.Events {
			if isGoal(ev.Kind) && ev.Side == side {
				src = append(src, ev)
			}
		}
		if s.Score[side] != e.score(side) || len(src) != s.Score[side] {
			continue
		}
		// 이미 짝을 지은 것끼리 먼저 뺀다
		rest, ours, used := []Event{}, []*Event{}, map[string]bool{}
		for _, in := range src {
			k := e.M.Link[in.Key]
			for i := range e.M.Events {
				if x := e.M.Events[i].Key; x == in.Key || x == k {
					used[x], used[in.Key] = true, true
				}
			}
			if !used[in.Key] {
				rest = append(rest, in)
			}
		}
		for i := range e.M.Events {
			if ev := &e.M.Events[i]; isGoal(ev.Kind) && ev.Side == side && !used[ev.Key] {
				ours = append(ours, ev)
			}
		}
		sort.SliceStable(ours, func(i, j int) bool { return ours[i].At < ours[j].At }) // 기록한 순서대로
		k := len(rest) - 1
		for i := len(ours) - 1; i >= 0 && k >= 0; i, k = i-1, k-1 {
			ev, in := ours[i], rest[k]
			if in.Player == "" {
				continue
			}
			in.Player, in.Assist = e.nameOf(names, in, in.PID, in.Player), e.nameOf(names, in, in.AID, in.Assist)
			switch {
			case !ev.Manual: // 데이터가 득점자를 고쳤다
				*ev = in
				e.M.Notified[in.Key] = true
				continue
			case ev.Player == "" || ev.Filled:
				ev.Min, ev.Extra = in.Min, in.Extra
				e.setScorer(ev.Key, in)
				ev.Filled = true
			}
			e.link(in.Key, ev.Key) // 직접 고른 이름은 그대로 둔다
		}
		// 점수에는 들어 있지만 기록이 없는 골. 경기 도중에 연결한 때다
		for ; k >= 0; k-- {
			if in := rest[k]; in.Player != "" && !e.M.Hidden[in.Key] {
				in.Player, in.Assist = e.nameOf(names, in, in.PID, in.Player), e.nameOf(names, in, in.AID, in.Assist)
				e.M.Notified[in.Key] = true
				e.M.Events = append(e.M.Events, in)
			}
		}
	}
	e.sortEvents()
}

package main

import (
	"errors"
	"time"
)

// Feeder 는 선택한 경기를 주기적으로 조회해 엔진에 넣는다.
type Feeder struct {
	app  *App
	wake chan struct{}
}

func (f *Feeder) poke() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

func (f *Feeder) loop() {
	fails, doneCount := 0, 0
	lastID, tries := 0, 0
	for {
		a := f.app
		a.E.mu.Lock()
		mode, id, kick := a.E.M.Mode, a.E.M.FixtureID, a.E.M.Kickoff
		pref := a.Cfg.Interval
		level := "all"
		if mode == "api" || mode == "replay" {
			level = a.Cfg.level()
		}
		a.E.mu.Unlock()

		if mode == "manual" || id == 0 {
			fails, doneCount, lastID = 0, 0, 0
			<-f.wake
			continue
		}
		if id != lastID {
			fails, doneCount, tries, lastID = 0, 0, 0, id
		}

		var fx apiFixture
		var err error
		var rep Snapshot
		same := false // 바뀐 것이 없으면 화면을 다시 그리게 하지 않는다
		if mode == "replay" {
			rep, err = a.replaySource(id)
		} else if mode == "demo" {
			fx = a.demo.fixture()
		} else if a.API.Key == "" {
			err = errors.New("API 키가 없습니다. 설정에서 키를 입력하세요")
		} else {
			if kick > 0 {
				a.API.know(id, kstDay(kick))
			}
			fx, err = a.API.fixture(id)
		}

		a.E.mu.Lock()
		if a.E.M.Mode != mode || a.E.M.FixtureID != id { // 그 사이 경기를 바꿨다
			a.E.mu.Unlock()
			continue
		}
		var wait time.Duration
		F := &a.E.F
		F.Remaining, F.Limit = a.API.quota()
		if err != nil {
			fails++
			wait = time.Duration(min(30*(1<<min(fails-1, 2)), 120)) * time.Second
			if errors.Is(err, errQuota) {
				wait = 10 * time.Minute
			}
			F.State, F.Message = "error", err.Error()
		} else if mode == "replay" {
			fails = 0
			was := a.E.replayMark()
			a.E.replayTick(rep, a.Names, level)
			same = F.State == "ok" && was == a.E.replayMark()
			wait = time.Second
			F.State, F.Message, F.LastOK = "ok", "", nowMs()
		} else {
			fails = 0
			s := convert(fx)
			a.E.apply(s, a.Names, level)
			rem := F.Remaining
			if mode == "api" && a.API.byDayOnly() { // 한 번 갱신에 두 번 조회한다
				rem /= 2
			}
			wait = nextPoll(s, rem, F.Limit, pref, time.Now())
			F.State, F.Message, F.LastOK = "ok", "", nowMs()
			if s.Status == "NS" {
				F.State = "wait"
			}
			if mode == "demo" {
				wait = time.Second
			}
			if level != "all" {
				wait = lineupPoll(s, tries, time.Now())
				if s.Status != "NS" {
					tries++
				}
				F.State = "wait"
				if wait == 0 {
					F.State = "lineup"
				}
				if at := a.E.scorerNeeded(); level == "scorer" && at > 0 {
					F.State = "scorer"
					if w := scorerPoll(nowMs()-at, F.Limit); wait == 0 || w < wait {
						wait = w
					}
				}
			} else {
				tries = 0
				if at := a.E.scorerNeeded(); at > 0 && F.Limit >= 1000 { // 횟수가 넉넉하면 득점자를 더 자주 찾는다
					wait = min(wait, scorerPoll(nowMs()-at, F.Limit))
				}
			}
			if level != "all" {
				doneCount = 0
			} else if a.E.holdAt != 0 { // 중계에서 끝나기를 기다리는 중
				doneCount = 0
				if F.Limit >= 1000 {
					wait = min(wait, 10*time.Second)
				}
			} else if s.Status == "FT" || s.Status == "CANC" || s.Status == "PST" {
				doneCount++
				if doneCount >= 3 || mode == "demo" {
					F.State = "done"
					wait = 0
				}
			} else {
				doneCount = 0
			}
		}
		F.Interval = int(wait / time.Second)
		F.Next = nowMs() + wait.Milliseconds()
		if wait == 0 {
			F.Next = 0
		}
		a.E.mu.Unlock()
		if !same {
			a.changed()
		}

		if wait == 0 {
			<-f.wake
			continue
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-f.wake:
			t.Stop()
		}
	}
}

// 라인업만 받을 때: 발표될 때까지 가끔 보고, 시작 5분 전에 한 번 더 확인한 뒤 멈춘다. 0이면 더 조회하지 않는다.
func lineupPoll(s Snapshot, tries int, now time.Time) time.Duration {
	has := len(s.Teams[0].XI) > 0 && len(s.Teams[1].XI) > 0
	until := time.UnixMilli(s.Kickoff).Sub(now)
	if s.Status == "NS" {
		if has && until <= 6*time.Minute {
			return 0
		}
		if has {
			return until - 5*time.Minute
		}
		return max(nextPoll(s, 50, 100, 0, now), 2*time.Minute)
	}
	if has || tries >= 4 || s.Status == "FT" || s.Status == "CANC" || s.Status == "PST" {
		return 0
	}
	return 5 * time.Minute
}

// 골이 난 뒤 득점자가 들어올 때까지 조회하는 간격
func scorerPoll(ageMs int64, limit int) time.Duration {
	switch {
	case limit >= 1000 && ageMs < 180_000:
		return 5 * time.Second
	case limit >= 1000:
		return 10 * time.Second
	case ageMs < 60_000:
		return 15 * time.Second
	case ageMs < 180_000:
		return 30 * time.Second
	}
	return time.Minute
}

// 남은 조회 횟수를 경기 끝까지 나눠 쓴다. 횟수가 넉넉한 요금제는 15초마다 조회한다.
func nextPoll(s Snapshot, remaining, limit, pref int, now time.Time) time.Duration {
	sec := func(n int) time.Duration { return time.Duration(n) * time.Second }
	rich := limit >= 1000
	switch s.Status {
	case "NS":
		until := time.UnixMilli(s.Kickoff).Sub(now)
		hasXI := len(s.Teams[0].XI) > 0
		switch {
		case until > 4*time.Hour:
			return min(until-3*time.Hour, 6*time.Hour)
		case until > 70*time.Minute:
			return min(until-65*time.Minute, time.Hour)
		case !hasXI && until > 9*time.Minute:
			return 8 * time.Minute
		case until > 3*time.Minute:
			return until - 2*time.Minute
		case rich:
			return sec(15)
		}
		return sec(45)
	case "FT", "CANC", "PST", "INT":
		return sec(60)
	}
	if pref > 0 && pref < 15 && (!rich || remaining >= 0 && remaining < 500) { // 횟수가 넉넉할 때만 15초보다 자주 본다
		pref = 15
	}
	if pref > 0 {
		return sec(pref)
	}
	if rich {
		return sec(15)
	}
	if s.Status == "HT" || s.Status == "BT" {
		return sec(120)
	}
	if remaining < 0 {
		return sec(60)
	}
	left := 10
	switch s.Status {
	case "1H":
		left = max(45-s.Elapsed, 0) + 4 + 51
		remaining -= 8 // 하프타임 몫
	case "2H":
		left = max(90-s.Elapsed, 0) + 6
	case "ET1", "ET2":
		left = max(120-s.Elapsed, 0) + 12
	}
	n := left * 60 / max(remaining-2, 1)
	return sec(min(max(n, 20), 110))
}

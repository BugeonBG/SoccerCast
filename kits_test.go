package main

import "testing"

func TestKitFile(t *testing.T) {
	full := 0
	for n, s := range kitFile.Teams {
		if teamDict[n] == "" {
			t.Error("한글 이름 없음", n)
		}
		for _, v := range kitVars {
			k := *s.at(v)
			if k == nil {
				if v == "home" || v == "away" && s.Third != nil {
					t.Fatal(n, v)
				}
				continue
			}
			full++
			if g, err := k.valid(); err != nil || g != *k {
				t.Error(n, v, g, *k, err)
			}
			if two(k) {
				continue
			}
			if d := kitDist(k.Body, k.Num); d < 110 {
				t.Error("등번호가 묻힌다", n, v, d)
			}
		}
	}
	for _, l := range []string{"en", "cl"} { // 프리미어리그와 챔피언스리그는 홈과 원정이 모두 있다
		s := &Schedule{lg: leagues[map[string]int{"en": 0, "cl": 2}[l]]}
		s.ready(2026)
		for _, m := range s.Matches {
			for _, n := range []string{eplName(m.Team1), eplName(m.Team2)} {
				if kitFile.Teams[n].Away == nil {
					t.Error("원정 유니폼 없음", l, n)
				}
			}
		}
	}
}

func kitEngine(h, a Team) *Engine {
	e := &Engine{}
	e.M.Teams = [2]Team{h, a}
	return e
}

func TestAutoKit(t *testing.T) {
	n := &Names{}
	for h, hs := range kitFile.Teams {
		for a := range kitFile.Teams {
			if a == h {
				continue
			}
			e := kitEngine(Team{Orig: h}, Team{Orig: a})
			e.autoKits(n)
			H, A := e.M.Teams[0], e.M.Teams[1]
			if H.KitVar != "home" || H.Color != hs.Home.Body || A.Kit == nil {
				t.Fatal(h, a)
			}
			if kitDist(H.Kit.Body, A.Kit.Body) < 90 {
				t.Error("두 팀 색이 비슷하다", h, a, A.KitVar)
			}
		}
	}
	// 데이터에 색이 있으면 그 색에 맞춘다
	for _, x := range []struct{ team, raw, want string }{{"Arsenal", "E1001A", "home"}, {"Arsenal", "1A2238", "away"}, {"Arsenal", "f5ef9c", "third"}, {"Newcastle", "FFFFFF", "home"}, {"Manchester United", "1840B0", "away"}, {"Tottenham", "ffffff", "home"}} {
		r, _ := Kit{Body: x.raw}.valid()
		r.Num = ""
		e := kitEngine(Team{Orig: "Brentford"}, Team{Orig: x.team, KitRaw: &r})
		e.autoKits(n)
		if g := e.M.Teams[1]; g.KitVar != x.want || g.KitHow != "data" {
			t.Error(x, g.KitVar)
		}
	}
	k := lineupKit([]byte(`{"player":{"primary":"00ff66","number":"ffffff","border":"00ff66"},"goalkeeper":{"primary":"111111","number":"ffffff","border":"111111"}}`))
	e := kitEngine(Team{Orig: "Arsenal"}, Team{Orig: "모르는 팀", KitRaw: k})
	e.autoKits(n)
	if g := e.M.Teams[1]; g.Kit == nil || g.Kit.Body != "#00FF66" || g.Kit.GK != "#111111" || g.KitVar != "" {
		t.Error(g.Kit)
	}
	if lineupKit([]byte(`null`)) != nil || lineupKit([]byte(`{"player":{}}`)) != nil {
		t.Error("색이 없으면 nil")
	}
	if kitKey(Team{Name: "맨유"}) != "Manchester United" || kitKey(Team{Name: "토트넘"}) != "Tottenham" {
		t.Error("한글 이름")
	}
}

func TestKitCmd(t *testing.T) {
	a := &App{dir: t.TempDir(), E: kitEngine(Team{Orig: "Arsenal", Color: "#010203"}, Team{Orig: "Liverpool", Color: "#040506"}), Names: &Names{}}
	do := func(c Cmd) error { return a.kitCmd(c) }
	T := &a.E.M.Teams[1]
	if do(Cmd{Cmd: "kit", Side: 1, S: "third"}) != nil || T.KitSel != "third" || T.Color != T.Kit.Body || T.Base != "#040506" {
		t.Fatal(T)
	}
	a.E.autoKits(a.Names) // 직접 고른 것은 그대로 둔다
	if T.KitSel != "third" || T.Kit.Body != kitFile.Teams["Liverpool"].Third.Body {
		t.Fatal(T.Kit)
	}
	if do(Cmd{Cmd: "kitSave", Side: 1, S: "home", Kit: &Kit{Body: "#123456"}}) != nil || T.Kit.Body != "#123456" || a.Names.kits("Liverpool").Home.Body != "#123456" {
		t.Fatal(T.Kit)
	}
	if do(Cmd{Cmd: "kitReset", Side: 1, S: "home"}) != nil || T.Kit.Body != kitFile.Teams["Liverpool"].Home.Body || len(a.Names.Kits) != 0 {
		t.Fatal(T.Kit, a.Names.Kits)
	}
	if do(Cmd{Cmd: "kit", Side: 1, S: "none"}) != nil || T.Kit != nil || T.Color != "#040506" {
		t.Fatal(T)
	}
	for _, c := range []Cmd{{Cmd: "kit", S: "xx"}, {Cmd: "kit", S: "custom"}, {Cmd: "kit", S: "custom", Kit: &Kit{Body: "red"}}, {Cmd: "kitSave", S: "auto", Kit: &Kit{Body: "#111111"}}} {
		if do(c) == nil {
			t.Error("받으면 안 된다", c)
		}
	}
}

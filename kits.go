package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"strings"
)

// 유니폼의 색과 무늬. 로고나 스폰서는 넣지 않는다
type Kit struct {
	Body   string `json:"body"`
	Sleeve string `json:"sleeve"`
	Trim   string `json:"trim"` // 깃과 소매 끝
	Num    string `json:"num"`  // 등번호
	Pat    string `json:"pat,omitempty"`
	Col2   string `json:"col2,omitempty"` // 무늬 색
	GK     string `json:"gk,omitempty"`   // 골키퍼
}

type KitSet struct {
	Name  string `json:"name"`
	Home  *Kit   `json:"home,omitempty"`
	Away  *Kit   `json:"away,omitempty"`
	Third *Kit   `json:"third,omitempty"`
}

var kitVars = []string{"home", "away", "third"}

func (s *KitSet) at(v string) **Kit {
	switch v {
	case "home":
		return &s.Home
	case "away":
		return &s.Away
	case "third":
		return &s.Third
	}
	return nil
}

var kitFile = func() (f struct {
	Season string            `json:"season"`
	Teams  map[string]KitSet `json:"teams"`
}) {
	b, _ := fs.ReadFile(webFS, "web/kits.json")
	json.Unmarshal(b, &f)
	return
}()

func upHex(s string) string {
	if !hexRe.MatchString(s) {
		return ""
	}
	return "#" + strings.ToUpper(strings.TrimPrefix(s, "#"))
}

func (k Kit) valid() (Kit, error) {
	k.Body = upHex(k.Body)
	if k.Body == "" {
		return k, errors.New("유니폼 색이 올바르지 않습니다")
	}
	def := func(s *string, d string) {
		if *s = upHex(*s); *s == "" {
			*s = d
		}
	}
	num := "#FFFFFF"
	if r, g, b := rgb(k.Body); r*.299+g*.587+b*.114 > 150 {
		num = "#16171B"
	}
	def(&k.Sleeve, k.Body)
	def(&k.Num, num)
	def(&k.Trim, k.Num)
	k.GK = upHex(k.GK)
	switch k.Pat {
	case "stripes", "pin", "hoops", "hpin", "sash", "half", "center", "band", "check", "zig", "grad":
		def(&k.Col2, k.Num)
	default:
		k.Pat, k.Col2 = "", ""
	}
	return k, nil
}

// 팀마다 유니폼을 찾는 이름. 영어 이름이 없으면 한글 이름으로 프리미어리그 팀을 찾아본다
func kitKey(t Team) string {
	if _, ok := kitFile.Teams[t.Orig]; ok {
		return t.Orig
	}
	if k, ok := nameIndex[foldName(t.Orig)]; ok && t.Orig != "" && kitFile.Teams[k].Home != nil {
		return k
	}
	n := strings.ReplaceAll(t.Name, " ", "")
	for k := range kitFile.Teams {
		for _, a := range strings.Split(teamDict[k], "|") {
			if a != "" && n == strings.ReplaceAll(a, " ", "") {
				return k
			}
		}
	}
	if t.Orig != "" {
		return t.Orig
	}
	return t.Name
}

// 들어 있는 유니폼 위에 사용자가 고친 것을 덮어쓴다
func (n *Names) kits(key string) KitSet {
	s := kitFile.Teams[key]
	u := n.Kits[key]
	for _, v := range kitVars {
		if p := *u.at(v); p != nil {
			*s.at(v) = p
		}
	}
	return s
}

// 두 색이 비슷한 넓이로 섞인 무늬
func two(k *Kit) bool {
	return k.Pat == "stripes" || k.Pat == "hoops" || k.Pat == "half" || k.Pat == "check"
}

func kitDist(a, b string) float64 {
	r1, g1, b1 := rgb(a)
	r2, g2, b2 := rgb(b)
	return math.Sqrt((r1-r2)*(r1-r2) + (g1-g2)*(g1-g2) + (b1-b2)*(b1-b2))
}

// 받은 색(raw)과 가장 가까운 유니폼을 고른다
func (s KitSet) nearest(raw Kit) (string, *Kit) {
	best, var1, kit := 130.0, "", (*Kit)(nil)
	for _, v := range kitVars {
		k := *s.at(v)
		if k == nil {
			continue
		}
		d := kitDist(raw.Body, k.Body)
		if two(k) { // 두 색이 비슷하게 섞인 옷은 둘 다 맞을 수 있다
			d = math.Min(d, kitDist(raw.Body, k.Col2)+25)
		}
		if raw.Num != "" { // 바탕이 비슷하면 등번호 색으로 가른다
			d += kitDist(raw.Num, k.Num) * .08
		}
		if d < best {
			best, var1, kit = d, v, k
		}
	}
	return var1, kit
}

// 자동으로 고르는 팀의 유니폼을 정한다. 데이터의 색이 있으면 그것에 맞추고, 없으면 홈팀은 홈, 원정팀은 겹치지 않는 것
func (e *Engine) autoKits(names *Names) {
	for i := range e.M.Teams {
		t := &e.M.Teams[i]
		if t.KitSel != "" && t.KitSel != "auto" {
			continue
		}
		set, raw := names.kits(kitKey(*t)), t.KitRaw
		t.Kit, t.KitVar, t.KitHow = nil, "", ""
		if raw != nil {
			if v, k := set.nearest(*raw); k != nil {
				t.Kit, t.KitVar, t.KitHow = k, v, "data"
			} else if raw.Num != "" {
				t.Kit, t.KitHow = raw, "data"
			}
			if t.Kit != nil && raw.GK != "" {
				c := *t.Kit
				c.GK = raw.GK
				t.Kit = &c
			}
		} else if set.Home != nil {
			t.Kit, t.KitVar, t.KitHow = set.Home, "home", "guess"
			if h := e.M.Teams[0].Kit; i == 1 && h != nil {
				far := -1.0
				for _, v := range kitVars {
					k := *set.at(v)
					if k == nil {
						continue
					}
					d := kitDist(h.Body, k.Body)
					if two(h) { // 줄무늬 옷은 무늬 색과도 겹치면 안 된다
						d = math.Min(d, kitDist(h.Col2, k.Body)+40)
					}
					if d > far {
						far, t.Kit, t.KitVar = d, k, v
					}
					if d > 120 {
						break
					}
				}
				if far < 90 { // 가진 유니폼이 모두 겹치면 임시 색을 입힌다
					w := "#F2F2F2"
					if kitDist(h.Body, w) < 200 || two(h) && kitDist(h.Col2, w) < 90 {
						w = "#1B2340"
					}
					if kitDist(h.Body, w) < 110 {
						w = "#F2C230"
					}
					k, _ := Kit{Body: w}.valid()
					t.Kit, t.KitVar = &k, ""
				}
			}
		}
	}
	e.kitColors()
}

// 점수판과 라인업의 팀 색을 유니폼에 맞춘다
func (e *Engine) kitColors() {
	for i := range e.M.Teams {
		t := &e.M.Teams[i]
		if t.Kit != nil && !e.V.NoKitColor && !t.OwnColor {
			if t.Base == "" {
				t.Base = t.Color
			}
			t.Color = t.Kit.Body
		} else if t.Base != "" {
			t.Color, t.Base = t.Base, ""
		}
	}
}

func (a *App) kitCmd(c Cmd) error {
	e, t := a.E, &a.E.M.Teams[c.Side]
	key := c.Key
	if key == "" {
		key = kitKey(*t)
	}
	t.OwnColor = false
	switch c.Cmd {
	case "kit":
		switch c.S {
		case "auto":
			t.KitSel, t.KitTeam = "auto", ""
			e.autoKits(a.Names)
			if t.Kit == nil {
				return errors.New("이 팀은 저장된 유니폼이 없습니다. 색을 직접 고르세요")
			}
			return nil
		case "none":
			t.Kit, t.KitVar, t.KitHow = nil, "", ""
		case "custom":
			if c.Kit == nil {
				return errors.New("유니폼 색이 없습니다")
			}
			k, err := c.Kit.valid()
			if err != nil {
				return err
			}
			t.Kit, t.KitVar, t.KitHow = &k, "", ""
		default:
			s := a.Names.kits(key)
			p := s.at(c.S)
			if p == nil || *p == nil {
				return errors.New("저장된 유니폼이 없습니다")
			}
			k := **p
			if k.GK == "" && t.KitRaw != nil {
				k.GK = t.KitRaw.GK
			}
			t.Kit, t.KitVar, t.KitHow = &k, c.S, ""
		}
		t.KitSel, t.KitTeam = c.S, key
		e.kitColors()
		return nil
	case "kitSave", "kitReset":
		u := a.Names.Kits[key]
		p := u.at(c.S)
		if p == nil || key == "" {
			return errors.New("홈, 원정, 서드 가운데 어디에 저장할지 고르세요")
		}
		*p = nil
		if c.Cmd == "kitSave" {
			if c.Kit == nil {
				return errors.New("유니폼 색이 없습니다")
			}
			k, err := c.Kit.valid()
			if err != nil {
				return err
			}
			*p = &k
		}
		u.Name = clean(t.Name, 24)
		if a.Names.Kits == nil {
			a.Names.Kits = map[string]KitSet{}
		}
		a.Names.Kits[key] = u
		if u.Home == nil && u.Away == nil && u.Third == nil {
			delete(a.Names.Kits, key)
		}
		if err := a.save("names.json", a.Names); err != nil {
			return err
		}
		s := a.Names.kits(key)
		if k := *s.at(c.S); k != nil {
			t.Kit, t.KitVar, t.KitHow, t.KitSel, t.KitTeam = k, c.S, "", c.S, key
		} else {
			t.Kit, t.KitVar, t.KitHow, t.KitSel = nil, "", "", "none"
		}
		e.kitColors()
	}
	return nil
}

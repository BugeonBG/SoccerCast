package main

import (
	"errors"
	"regexp"
)

// 이름을 붙여 저장해 둔 설정 한 벌. API 키와 경기 내용은 넣지 않는다
type Preset struct {
	Name     string `json:"name"`
	At       int64  `json:"at"`
	View     View   `json:"view"`
	Source   string `json:"source"`
	Level    string `json:"level"`
	Interval int    `json:"interval"`
}

const maxPresets = 30

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func defaultView() View {
	return View{Scene: "side", SideTeam: "both", Lineup: "both", Cam: true, ClockMode: "full", GoalFx: "cast", Alerts: true, GoalSec: 8, CardSec: 6, Style: "shirt"}
}

// 잘못된 값은 기본값으로 바꾼다
func (v View) valid() View {
	pick := func(s *string, def string, ok ...string) {
		for _, x := range ok {
			if *s == x {
				return
			}
		}
		*s = def
	}
	v.GoalSec, v.CardSec = min(max(v.GoalSec, 3), 20), min(max(v.CardSec, 3), 20)
	pick(&v.GoalFx, "cast", "big", "small")
	pick(&v.Style, "shirt", "night", "vivid", "white", "locker", "sticker", "band", "list", "card", "chalk", "neon", "clear")
	pick(&v.Scene, "side", "pred", "bug", "board", "lineup", "off")
	pick(&v.Lineup, "both", "home", "away")
	pick(&v.SideTeam, "both", "one", "auto", "home", "away")
	pick(&v.ClockMode, "full", "min")
	pick(&v.BugStyle, "", "flat")
	pick(&v.BugColor, "", "team", "one")
	pick(&v.Pitch, "", "auto", "green", "cl", "custom")
	for _, c := range []*string{&v.Bg, &v.Accent, &v.Plate, &v.Dark, &v.Tab, &v.Grass} {
		if !hexColor.MatchString(*c) {
			*c = ""
		}
	}
	size := func(p *int, lo, hi int) {
		if *p == 100 {
			*p = 0
		}
		if *p != 0 {
			*p = min(max(*p, lo), hi)
		}
	}
	size(&v.LineSize, 50, 120)
	size(&v.KitSize, 70, 160)
	size(&v.NameSize, 70, 160)
	size(&v.Lit, 50, 150)
	at := func(p *Pos) *Pos {
		if p == nil || p.A != "l" && p.A != "c" && p.A != "r" {
			return nil
		}
		return &Pos{p.A, min(max(p.X, 0), 1920), min(max(p.Y, 0), 1080)}
	}
	spots := map[string]Spot{}
	for _, k := range []string{"side", "pred", "bug"} { // 점수판이 나오는 화면
		if s := (Spot{at(v.Spot[k].Bug), at(v.Spot[k].Clk)}); s.Bug != nil || s.Clk != nil {
			spots[k] = s
		}
	}
	v.Spot = nil
	if len(spots) > 0 {
		v.Spot = spots
	}
	return v
}

func (p Preset) valid() Preset {
	p.Name, p.View = clean(p.Name, 20), p.View.valid()
	if p.Source != "data" {
		p.Source = "screen"
	}
	if p.Level != "lineup" && p.Level != "all" {
		p.Level = "scorer"
	}
	if p.Interval != 0 {
		p.Interval = min(max(p.Interval, 5), 90)
	}
	return p
}

func (a *App) presetPut(p Preset) error {
	if p.Name == "" {
		return errors.New("저장할 이름을 적으세요")
	}
	for i := range a.Presets {
		if a.Presets[i].Name == p.Name {
			a.Presets[i] = p
			return nil
		}
	}
	if len(a.Presets) >= maxPresets {
		return errors.New("설정은 30개까지 저장할 수 있습니다. 안 쓰는 것을 지우세요")
	}
	a.Presets = append(a.Presets, p)
	return nil
}

func (a *App) presetSave(name string) error {
	src := a.Cfg.Source
	p := Preset{Name: name, At: nowMs(), View: a.E.V, Source: src, Level: a.Cfg.level(), Interval: a.Cfg.Interval}
	if src == "data" && a.Cfg.Level != "" { // 데이터로 받는 중에도 화면으로 볼 때의 선택을 남긴다
		p.Level = a.Cfg.Level
	}
	if err := a.presetPut(p.valid()); err != nil {
		return err
	}
	return a.save("presets.json", a.Presets)
}

func (a *App) presetDel(name string) error {
	for i := range a.Presets {
		if a.Presets[i].Name == name {
			a.Presets = append(a.Presets[:i:i], a.Presets[i+1:]...)
			return a.save("presets.json", a.Presets)
		}
	}
	return errors.New("저장한 설정을 찾지 못했습니다")
}

func (a *App) presetImport(in []Preset) error {
	old := append([]Preset{}, a.Presets...)
	n := 0
	for _, p := range in {
		if p = p.valid(); p.Name == "" {
			continue
		}
		if err := a.presetPut(p); err != nil {
			a.Presets = old
			return err
		}
		n++
	}
	if n == 0 {
		return errors.New("파일에 저장된 설정이 없습니다")
	}
	return a.save("presets.json", a.Presets)
}

// 저장한 설정을 적용한다. 방송 중에 화면이 갑자기 바뀌지 않게 지금 화면은 그대로 둔다.
// 데이터를 받는 방식이 바뀌었으면 true
func (a *App) apply(p Preset) (bool, error) {
	p = p.valid()
	p.View.Scene = a.E.V.Scene
	a.E.V = p.View
	src := a.Cfg.Source
	if src == "" {
		src = "screen"
	}
	moved := src != p.Source || a.Cfg.level() != p.Level && p.Source == "screen" || a.Cfg.Interval != p.Interval
	a.Cfg.Source, a.Cfg.Level, a.Cfg.Interval, a.Cfg.Detail = p.Source, p.Level, p.Interval, false
	return moved, a.save("config.json", a.Cfg)
}

func (a *App) presetLoad(name string) (bool, error) {
	for _, p := range a.Presets {
		if p.Name == name {
			return a.apply(p)
		}
	}
	return false, errors.New("저장한 설정을 찾지 못했습니다")
}

package main

import (
	"io/fs"
	"regexp"
	"strings"
)

// 패치노트 한 버전. web/notes.txt 에 적고, 깃허브 릴리스 설명도 같은 파일에서 뽑는다
type Note struct {
	Ver   string     `json:"ver"`
	Date  string     `json:"date"`
	Items []NoteItem `json:"items"`
}
type NoteItem struct {
	Kind string `json:"kind"` // 추가, 개선, 수정
	Text string `json:"text"`
}

var noteHead = regexp.MustCompile(`^\[(\d+\.\d+\.\d+)\]\s+(\d{4}-\d{2}-\d{2})$`)

func parseNotes(s string) []Note {
	out := []Note{}
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if h := noteHead.FindStringSubmatch(l); h != nil {
			out = append(out, Note{Ver: h[1], Date: h[2]})
		} else if k, t, ok := strings.Cut(l, ": "); ok && len(out) > 0 {
			n := &out[len(out)-1]
			n.Items = append(n.Items, NoteItem{k, t})
		}
	}
	return out
}

func patchNotes() []Note {
	b, _ := fs.ReadFile(webFS, "web/notes.txt")
	return parseNotes(string(b))
}

// 처음 설치한 사람에게는 바뀐 점을 띄우지 않는다
func (a *App) initSeen(fresh bool) {
	if fresh && a.Cfg.SeenVer == "" {
		a.Cfg.SeenVer = version
		a.save("config.json", a.Cfg)
	}
}

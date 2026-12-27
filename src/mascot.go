package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
)

// 점수판 가운데에 넣는 그림. 사용자가 고른 그림을 이 컴퓨터에만 저장하고, 프로그램이나 저장소에는 넣지 않는다.
// 조작판이 PNG 로 줄여서 보낸다

const mascotMax = 1500 << 10

func (a *App) mascotPath() string { return filepath.Join(a.dir, "mascot.png") }

// 그림이 바뀌면 달라지는 값. 없으면 빈 값
func mascotTag(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:4])
}

func (a *App) mascotLoad() {
	b, _ := os.ReadFile(a.mascotPath())
	a.mascotMu.Lock()
	a.mascot, a.mascotID = b, mascotTag(b)
	a.mascotMu.Unlock()
}

func (a *App) mascotNow() string {
	a.mascotMu.Lock()
	defer a.mascotMu.Unlock()
	return a.mascotID
}

func (a *App) mascotGet(w http.ResponseWriter, r *http.Request) {
	a.mascotMu.Lock()
	b := a.mascot
	a.mascotMu.Unlock()
	if len(b) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

func (a *App) mascotSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PNG []byte `json:"png"` // 비어 있으면 뺀다
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, mascotMax*2)).Decode(&in) != nil || len(in.PNG) > mascotMax {
		reply(w, nil, errors.New("그림이 너무 큽니다. 더 작은 그림을 고르세요"))
		return
	}
	var err error
	if len(in.PNG) == 0 {
		if err = os.Remove(a.mascotPath()); os.IsNotExist(err) {
			err = nil
		}
	} else {
		c, e := png.DecodeConfig(bytes.NewReader(in.PNG))
		if e != nil || c.Width < 8 || c.Height < 8 || c.Width > 1200 || c.Height > 1200 {
			reply(w, nil, errors.New("이 그림은 쓸 수 없습니다. PNG나 JPG 그림을 고르세요"))
			return
		}
		err = os.WriteFile(a.mascotPath(), in.PNG, 0o600)
	}
	if err != nil {
		reply(w, nil, errors.New("그림을 저장하지 못했습니다"))
		return
	}
	a.mascotMu.Lock()
	a.mascot, a.mascotID = in.PNG, mascotTag(in.PNG)
	a.mascotMu.Unlock()
	a.changed()
	reply(w, map[string]bool{"ok": true}, nil)
}

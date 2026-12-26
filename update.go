package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 실행할 때 깃허브 릴리스에 새 버전이 있으면 받아서 바꾸고 다시 켠다.
// 켜 둔 동안에는 새 버전이 있다고 알리기만 하고, 누르면 켜 둔 채로 바꾼다(hot.go). 인터넷이 안 되거나 실패하면 지금 버전으로 그냥 켠다.

// 깃허브에서 빌드할 때 -X main.repo=계정/저장소 로 넣는다. 비어 있으면 업데이트를 확인하지 않는다
var repo string

type Release struct {
	Version string                 `json:"version"`
	Files   map[string]ReleaseFile `json:"files"` // main, test, manager
}

type ReleaseFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type UpdateState struct {
	State string `json:"state"` // new(새 버전 있음), get, swap, fail, done, latest(지금이 최신), nocheck(확인 못 함)
	Ver   string `json:"ver"`
	Pct   int    `json:"pct"`
	Msg   string `json:"msg"`
}

func updateBase() string {
	if v := os.Getenv("SOCCERCAST_UPDATE_URL"); v != "" {
		return v // 시험용
	}
	if repo == "" {
		return ""
	}
	return "https://github.com/" + repo + "/releases/latest/download"
}

func versionParts(s string) (out [3]int, ok bool) {
	p := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(p) != 3 {
		return out, false
	}
	for i, x := range p {
		n, err := strconv.Atoi(x)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func newer(latest, now string) bool {
	a, ok1 := versionParts(latest)
	b, ok2 := versionParts(now)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func updateClient(base string) *http.Client {
	return &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || strings.HasPrefix(base, "https://") && r.URL.Scheme != "https" {
			return errors.New("안전하지 않은 주소로 넘어갑니다")
		}
		return nil
	}}
}

func fetchRelease(base string, wait time.Duration) (Release, error) {
	var rel Release
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/latest.json", nil)
	if err != nil {
		return rel, err
	}
	res, err := updateClient(base).Do(req)
	if err != nil {
		return rel, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return rel, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&rel)
	return rel, err
}

type countWriter struct {
	n, total int64
	pct      int
	f        func(int)
}

func (c *countWriter) Write(b []byte) (int, error) {
	c.n += int64(len(b))
	if p := int(c.n * 100 / max(c.total, 1)); p != c.pct {
		c.pct = p
		c.f(min(p, 100))
	}
	return len(b), nil
}

// 새 파일을 옆에 받아 크기와 지문(SHA-256)을 확인한다
func download(base string, f ReleaseFile, dst string, progress func(int)) error {
	if f.Name == "" || strings.ContainsAny(f.Name, `/\`) || f.Size < 1000 || f.Size > 100<<20 || len(f.SHA256) != 64 {
		return errors.New("업데이트 정보가 올바르지 않습니다")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/"+f.Name, nil)
	if err != nil {
		return err
	}
	res, err := updateClient(base).Do(req)
	if err != nil {
		return errors.New("새 버전을 받는 중에 연결이 끊겼습니다")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("새 버전을 받지 못했습니다 (%d)", res.StatusCode)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return errors.New("프로그램이 있는 폴더에 쓸 수 없습니다. 다운로드 폴더 같은 곳으로 옮겨 주세요")
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h, &countWriter{total: f.Size, f: progress}), io.LimitReader(res.Body, f.Size+1))
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return errors.New("새 버전을 받는 중에 연결이 끊겼습니다")
	}
	if n != f.Size || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), f.SHA256) {
		return errors.New("받은 파일이 올바르지 않아 쓰지 않았습니다")
	}
	return nil
}

// 실행 중인 파일은 지울 수 없지만 이름은 바꿀 수 있다. 실패하면 원래대로 돌린다
func swapExe(exe, fresh string) error {
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return errors.New("이전 파일을 바꾸지 못했습니다")
	}
	if err := os.Rename(fresh, exe); err != nil {
		os.Rename(old, exe)
		return errors.New("새 파일로 바꾸지 못했습니다")
	}
	return nil
}

func exePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

func (a *App) setUpdate(s UpdateState) {
	a.updMu.Lock()
	a.upd = s
	a.updMu.Unlock()
}

func (a *App) updateState() UpdateState {
	a.updMu.Lock()
	defer a.updMu.Unlock()
	return a.upd
}

// 켤 때 한 번: 업데이트를 확인하고 창을 연다
func (a *App) launch(u string, show bool, win int) {
	open := func(path string) {
		if show && hotStart {
			go a.adoptWindow(u, win)
		} else if show {
			go a.runWindow(u + path)
		}
	}
	just := os.Getenv("SOCCERCAST_UPDATED")
	os.Unsetenv("SOCCERCAST_UPDATED")
	exe, err := exePath()
	if err == nil {
		go func() { // 지난 업데이트가 남긴 이전 파일을 치운다
			for i := 0; i < 20 && os.Remove(exe+".old") != nil; i++ {
				if _, e := os.Stat(exe + ".old"); os.IsNotExist(e) {
					return
				}
				time.Sleep(500 * time.Millisecond)
			}
		}()
	}
	if just != "" {
		a.setUpdate(UpdateState{State: "done", Ver: version})
	}
	base := updateBase()
	if err != nil || base == "" || just != "" || a.Cfg.NoUpdate {
		open("")
		a.updateLoop(a.Cfg.NoUpdate)
		return
	}
	rel, err := fetchRelease(base, 4*time.Second)
	if err != nil || !newer(rel.Version, version) || a.Cfg.BadUpdate == rel.Version {
		open("")
		a.updateLoop(false)
		return
	}
	a.setUpdate(UpdateState{State: "get", Ver: rel.Version})
	open("/updating")
	err = a.applyUpdate(base, rel, exe, false)
	if err != nil {
		a.setUpdate(UpdateState{State: "fail", Ver: rel.Version, Msg: err.Error()})
		a.changed()
		a.updateLoop(false)
	}
}

func (a *App) applyUpdate(base string, rel Release, exe string, hot bool) error {
	fresh := exe + ".new"
	defer os.Remove(fresh)
	err := download(base, rel.Files[updateKind()], fresh, func(p int) {
		a.setUpdate(UpdateState{State: "get", Ver: rel.Version, Pct: p})
		if hot && p%5 == 0 {
			a.changed()
		}
	})
	if err != nil {
		return err
	}
	if err := swapExe(exe, fresh); err != nil {
		return err
	}
	// 새 버전이 스스로 낮은 버전이라고 하면 매번 다시 받게 되므로, 한 번 시도한 버전을 적어 둔다
	a.E.mu.Lock()
	a.Cfg.BadUpdate = rel.Version
	a.save("config.json", a.Cfg)
	a.E.mu.Unlock()
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "SOCCERCAST_UPDATED=1")
	if hot {
		a.setUpdate(UpdateState{State: "swap", Ver: rel.Version, Pct: 100})
		a.changed()
		err := a.handOff(cmd)                                     // 잘되면 여기서 끝난다
		for i := 0; i < 20 && os.Rename(exe, fresh) != nil; i++ { // 백신이 잠깐 붙들고 있을 수 있다
			time.Sleep(250 * time.Millisecond)
		}
		os.Rename(exe+".old", exe)
		return err
	}
	if err := cmd.Start(); err != nil { // 백신이 막는 등으로 새 파일이 안 켜지면 이전 것으로 되돌린다
		os.Rename(exe, fresh)
		os.Rename(exe+".old", exe)
		return errors.New("새 버전을 켜지 못해 이전 버전으로 되돌렸습니다")
	}
	return nil // 새 프로그램이 /api/quit 으로 자리를 넘겨받는다
}

const updatingHTML = `<!DOCTYPE html><html lang="ko"><meta charset="utf-8"><title>SoccerCast 업데이트</title><meta name="theme-color" content="#E3D4B8"><style>
@font-face{font-family:Pret;src:url(fonts/pretendard.woff2) format("woff2");font-weight:45 920}
body{margin:0;height:100vh;display:grid;place-content:center;justify-items:center;gap:18px;background:#EFE5D3;color:#29241D;font:600 18px/1.5 Pret,sans-serif}svg{width:84px}
#b{width:360px;height:10px;border-radius:5px;background:#DCCDB2;overflow:hidden}#b i{display:block;height:100%;width:0;background:#1A2036;transition:width .3s}p{margin:0}small{font-weight:500;color:#6B5F4E;font-size:15px}</style>
<svg viewBox="0 0 64 64" aria-hidden="true"><rect width="64" height="64" rx="12" fill="#1A2036"/><path d="M18 10h16L24 54H8z" fill="#0F86AC"/><path d="M40 10h16L46 54H30z" fill="#E4572E"/></svg>
<p id="t" role="status">새 버전으로 업데이트하고 있습니다</p><div id="b"><i></i></div><small>끝나면 저절로 다시 열립니다.</small>
<script>const go=()=>location.replace('./');setInterval(async()=>{try{const s=await(await fetch('api/update')).json();if(s.state!=='get')return go();t.textContent='새 버전('+s.ver+')으로 업데이트하고 있습니다';b.firstChild.style.width=s.pct+'%'}catch{}},400)</script></html>`

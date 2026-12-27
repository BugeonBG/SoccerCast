package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// 프로그램을 켜 둔 채로 새 버전으로 바꾼다.
// 새 프로그램이 뒤에서 켜져 경기 상태, 초대 코드, 조작판 창을 넘겨받고, 이전 프로그램은 새 것이 제대로 답할 때까지 기다렸다가 물러난다.
// 새 것이 답하지 않으면 이전 프로그램이 그대로 이어서 한다. 조작판 창은 닫지 않으므로 화면 캡처도 끊기지 않는다.

const hotEnv = "SOCCERCAST_HOT"

type handover struct {
	Code string `json:"code"` // 초대 코드
	Win  int    `json:"win"`  // 조작판 창
}

func updateKind() string {
	switch {
	case managerBuild != "":
		return "manager"
	case testBuild != "":
		return "test"
	}
	return "main"
}

// 켜 둔 동안에도 가끔 새 버전이 있는지 본다. 알리기만 하고 저절로 바꾸지는 않는다
func (a *App) updateLoop(now bool) {
	every := 30 * time.Minute
	if n, err := strconv.Atoi(os.Getenv("SOCCERCAST_UPDATE_EVERY")); err == nil && n > 0 {
		every = time.Duration(n) * time.Second // 시험용
	}
	for {
		if now {
			a.lookUpdate(false)
		}
		now = true
		time.Sleep(every)
	}
}

func (a *App) lookUpdate(asked bool) {
	base := updateBase()
	if s := a.updateState().State; base == "" || s == "get" || s == "swap" {
		return
	}
	rel, err := fetchRelease(base, 8*time.Second)
	bad := a.badUpdate() // updMu 를 쥔 채로 E.mu 를 잡으면 서로 기다리게 된다
	a.updMu.Lock()
	was := a.upd
	switch {
	case a.upd.State == "get" || a.upd.State == "swap":
	case err != nil:
		if asked {
			a.upd = UpdateState{State: "nocheck"}
		}
	case newer(rel.Version, version) && (asked || bad != rel.Version):
		a.upd = UpdateState{State: "new", Ver: rel.Version}
	case asked:
		a.upd = UpdateState{State: "latest", Ver: version}
	}
	same := was == a.upd
	a.updMu.Unlock()
	if !same {
		a.changed()
	}
}

func (a *App) badUpdate() string {
	a.E.mu.Lock()
	defer a.E.mu.Unlock()
	return a.Cfg.BadUpdate
}

func (a *App) hotUpdate() error {
	a.E.mu.Lock()
	mode := a.E.M.Mode
	a.E.mu.Unlock()
	if mode == "demo" || mode == "replay" {
		return errors.New("연습 경기나 다시보기 시험을 끝낸 뒤에 업데이트하세요")
	}
	base := updateBase()
	exe, err := exePath()
	if base == "" || err != nil {
		return errors.New("이 프로그램은 자동으로 업데이트할 수 없습니다")
	}
	a.updMu.Lock()
	defer a.updMu.Unlock()
	if a.upd.State == "get" || a.upd.State == "swap" {
		return nil
	}
	a.upd = UpdateState{State: "get", Ver: a.upd.Ver}
	go func() {
		rel, err := fetchRelease(base, 8*time.Second)
		if err != nil {
			err = errors.New("업데이트를 확인하지 못했습니다. 인터넷 연결을 확인하세요")
		} else if !newer(rel.Version, version) {
			a.setUpdate(UpdateState{State: "latest", Ver: version})
			a.changed()
			return
		} else {
			err = a.applyUpdate(base, rel, exe, true)
		}
		if err != nil {
			a.setUpdate(UpdateState{State: "fail", Ver: rel.Version, Msg: err.Error()})
			a.changed()
		}
	}()
	return nil
}

// 새 프로그램을 켜고 자리를 넘긴다. 잘되면 돌아오지 않는다
func (a *App) handOff(cmd *exec.Cmd) error {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	a.hotMu.Lock()
	a.hotKey, a.handed = hex.EncodeToString(b), make(chan struct{})
	key, handed := a.hotKey, a.handed
	a.hotMu.Unlock()
	defer func() {
		a.hotMu.Lock()
		a.hotKey = ""
		a.hotMu.Unlock()
	}()
	cmd.Env = append(cmd.Env, hotEnv+"="+key)
	if err := cmd.Start(); err != nil {
		return err
	}
	dead := make(chan struct{})
	go func() { cmd.Wait(); close(dead) }()
	select {
	case <-handed:
	case <-dead:
	case <-time.After(40 * time.Second): // 백신이 새 파일을 살펴보는 시간을 넉넉히 준다
	}
	ok := false
	select {
	case <-handed:
		for i := 0; i < 40 && !ok; i++ {
			select {
			case <-dead:
				i = 40
			case <-time.After(250 * time.Millisecond):
				ok = pingPid(a.port) == cmd.Process.Pid
			}
		}
	default:
		a.hotMu.Lock() // 뒤늦게 넘겨받으러 오지 못하게 한다
		a.hotKey = ""
		a.hotMu.Unlock()
	}
	if ok {
		os.Exit(0) // 저장은 넘길 때 했다. 창은 닫지 않는다
	}
	cmd.Process.Kill()
	<-dead
	if a.handing.Load() {
		a.takeBack()
	}
	return errors.New("새 버전이 켜지지 않아 이전 버전으로 계속합니다")
}

func pingPid(port int) int {
	c := http.Client{Timeout: time.Second}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", port))
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	var p struct {
		Pid int `json:"pid"`
	}
	json.NewDecoder(res.Body).Decode(&p)
	return p.Pid
}

// 새 프로그램이 부른다. 상태를 저장하고 그 순간에 멈춘 뒤 포트를 비운다
func (a *App) handover(w http.ResponseWriter, r *http.Request) {
	var c Cmd
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&c)
	a.hotMu.Lock()
	ok := a.hotKey != "" && c.Key == a.hotKey
	if ok {
		a.hotKey = ""
	}
	handed := a.handed
	a.hotMu.Unlock()
	if !ok {
		http.Error(w, "forbidden", 403)
		return
	}
	a.handing.Store(true)
	a.saveMu.Lock()
	a.E.mu.Lock() // 물러날 때까지 풀지 않는다. 저장한 뒤에 들어온 명령이 사라지지 않고 실패로 돌아간다
	a.writeLast()
	a.saveMu.Unlock()
	h := handover{Code: a.linkCode}
	a.winMu.Lock()
	if a.win != nil {
		h.Win = a.win.Pid
	}
	a.winMu.Unlock()
	reply(w, h, nil)
	go func() {
		time.Sleep(60 * time.Millisecond)
		a.lanStop()
		a.linkMu.Lock()
		host := a.host
		a.host = nil
		a.linkMu.Unlock()
		if host != nil { // 매니저에게 방송이 끝났다고 하지 않고 조용히 비킨다
			go host.r.close()
		}
		go a.guestLeave()
		a.srvMu.Lock()
		a.srv.Close()
		a.srvMu.Unlock()
		close(handed)
	}()
}

// 새 프로그램이 켜지지 않았다. 멈췄던 곳에서 이어서 한다
func (a *App) takeBack() {
	var ln net.Listener
	for i := 0; i < 50 && ln == nil; i++ {
		ln, _ = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", a.port))
		if ln == nil {
			time.Sleep(200 * time.Millisecond)
		}
	}
	lan, link, code, name := a.Cfg.Lan, a.Cfg.Link, a.Cfg.LinkCode, a.Cfg.LinkName
	a.E.mu.Unlock()
	a.handing.Store(false)
	if ln == nil {
		fatal("업데이트를 마치지 못했습니다. 프로그램을 다시 실행하세요. 경기 상태는 저장되어 있습니다.")
	}
	if lan {
		a.lanStart()
	}
	if link && !a.manager {
		go a.linkApply()
	}
	if c, ok := cleanCode(code); ok && a.manager {
		go a.guestJoin(c, name)
	}
	a.back <- ln
}

// 조작판과 방송 화면에 답한다. 자리를 넘기는 동안에는 멈추고, 되돌아오면 다시 답한다
func (a *App) serve(ln net.Listener) error {
	for {
		s := &http.Server{Handler: a.handler()}
		a.srvMu.Lock()
		a.srv = s
		a.srvMu.Unlock()
		err := s.Serve(ln)
		if !a.handing.Load() {
			return err
		}
		ln = <-a.back
	}
}

// 켜질 때: 이전 프로그램에게서 자리를 넘겨받는다
func takeHandover(port int, key string) (handover, net.Listener, error) {
	var h handover
	b, _ := json.Marshal(Cmd{Key: key})
	c := http.Client{Timeout: 5 * time.Second}
	res, err := c.Post(fmt.Sprintf("http://127.0.0.1:%d/api/handover", port), "application/json", bytes.NewReader(b))
	if err != nil {
		return h, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return h, nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&h); err != nil {
		return h, nil, err
	}
	c.CloseIdleConnections()
	for i := 0; i < 100; i++ {
		ln, e := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if e == nil {
			return h, ln, nil
		}
		err = e
		time.Sleep(50 * time.Millisecond)
	}
	return h, nil, err
}

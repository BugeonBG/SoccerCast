package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
)

// 투컴 방송: 같은 공유기에 있는 다른 컴퓨터의 OBS가 방송 화면만 볼 수 있게 연다.
// 조작판, 명령, API 키는 이 문으로 나가지 않는다. 주소에 든 암호를 모르면 아무것도 보이지 않는다.

type LanInfo struct {
	On   bool     `json:"on"`
	URLs []string `json:"urls"`
}

func (a *App) lanStart() error {
	a.lanMu.Lock()
	defer a.lanMu.Unlock()
	if a.lanSrv != nil {
		return nil
	}
	if a.Cfg.LanKey == "" {
		b := make([]byte, 6)
		if _, err := rand.Read(b); err != nil {
			return errors.New("주소를 만들지 못했습니다")
		}
		a.Cfg.LanKey = hex.EncodeToString(b)
	}
	ln, err := net.Listen("tcp4", fmt.Sprintf(":%d", a.port+1))
	if err != nil {
		return fmt.Errorf("%d번 포트를 다른 프로그램이 쓰고 있어 켜지 못했습니다", a.port+1)
	}
	a.lanSrv = &http.Server{Handler: a.lanHandler(a.Cfg.LanKey)}
	go a.lanSrv.Serve(ln)
	return nil
}

func (a *App) lanStop() {
	a.lanMu.Lock()
	defer a.lanMu.Unlock()
	if a.lanSrv != nil {
		a.lanSrv.Close()
		a.lanSrv = nil
	}
}

func nearby(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

func (a *App) lanHandler(key string) http.Handler {
	full := a.handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := strings.CutPrefix(r.URL.Path, "/"+key+"/")
		if !ok || r.Method != "GET" || !nearby(r.RemoteAddr) || !(p == "overlay" || p == "stream" || p == "kit.js" || p == "mascot" || strings.HasPrefix(p, "fonts/") && !strings.Contains(p, "..")) {
			http.Error(w, "forbidden", 403)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path, r2.URL.RawPath, r2.Host = "/"+p, "", "localhost"
		full.ServeHTTP(w, r2)
	})
}

// 이 컴퓨터의 집 안 주소. 인터넷에 나갈 때 쓰는 것을 맨 앞에 둔다
func (a *App) lanInfo() LanInfo {
	a.lanMu.Lock()
	defer a.lanMu.Unlock()
	info := LanInfo{On: a.lanSrv != nil, URLs: []string{}}
	if !info.On {
		return info
	}
	first := ""
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil { // 실제로 보내지는 않고 어느 주소를 쓸지만 본다
		first, _, _ = net.SplitHostPort(c.LocalAddr().String())
		c.Close()
	}
	add := func(ip string) {
		info.URLs = append(info.URLs, fmt.Sprintf("http://%s:%d/%s/overlay", ip, a.port+1, a.Cfg.LanKey))
	}
	if ip := net.ParseIP(first); ip != nil && ip.IsPrivate() {
		add(first)
	} else {
		first = ""
	}
	addrs, _ := net.InterfaceAddrs()
	for _, x := range addrs {
		if n, ok := x.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() && n.IP.String() != first {
			add(n.IP.String())
		}
	}
	return info
}

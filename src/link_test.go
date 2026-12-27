package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// 시험용 작은 중계 서버
type fakeBroker struct {
	ln   net.Listener
	mu   sync.Mutex
	subs map[net.Conn]string
	got  [][]byte // 지나간 것 모두
	drop bool     // 전달하지 않는다
}

func newBroker(t *testing.T) *fakeBroker {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &fakeBroker{ln: ln, subs: map[net.Conn]string{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go b.serve(c)
		}
	}()
	t.Cleanup(b.kill)
	return b
}

func (b *fakeBroker) url() string { return "tcp://" + b.ln.Addr().String() }
func (b *fakeBroker) kill() {
	b.ln.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs {
		c.Close()
	}
}

func (b *fakeBroker) serve(c net.Conn) {
	defer func() {
		b.mu.Lock()
		delete(b.subs, c)
		b.mu.Unlock()
		c.Close()
	}()
	r := bufio.NewReader(c)
	for {
		h, p, err := readPacket(r)
		if err != nil {
			return
		}
		switch h >> 4 {
		case 1:
			c.Write([]byte{0x20, 2, 0, 0})
		case 8:
			n := int(binary.BigEndian.Uint16(p[2:]))
			b.mu.Lock()
			b.subs[c] = string(p[4 : 4+n])
			c.Write([]byte{0x90, 3, p[0], p[1], 0})
			b.mu.Unlock()
		case 12:
			c.Write([]byte{0xD0, 0})
		case 3:
			b.forward(packet(h, p), p)
		}
	}
}

func (b *fakeBroker) forward(raw, p []byte) {
	n := int(binary.BigEndian.Uint16(p))
	b.mu.Lock()
	defer b.mu.Unlock()
	b.got = append(b.got, append([]byte{}, raw...))
	for c, s := range b.subs {
		if s == string(p[2:2+n]) && !b.drop {
			c.Write(raw)
		}
	}
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("기다리다 끝남: " + what)
}

func TestLinkCode(t *testing.T) {
	for i := 0; i < 200; i++ {
		c := newCode()
		if g, ok := cleanCode(" " + strings.ToLower(c[:4]+" "+c[4:]) + "\n"); !ok || g != c || len(c) != 8 || !strings.ContainsAny(c, codeDigits) || !strings.ContainsAny(c, codeLetters) {
			t.Fatal(c, g)
		}
	}
	for _, s := range []string{"", "ABCDE", "ABCD2340", "ABCD23456", "ABCD234가"} {
		if _, ok := cleanCode(s); ok {
			t.Error(s)
		}
	}
	a, b := keyOf("ABCD2345"), keyOf("ABCD2346")
	var m linkMsg
	s := a.seal(a.toHost, linkMsg{T: "ping", Mid: "x"})
	if a.toHost == b.toHost || b.open(a.toHost, s, &m) || a.open(a.toOthers, s, &m) || !a.open(a.toHost, s, &m) || m.Mid != "x" {
		t.Error("코드가 다르면 열리면 안 된다")
	}
	if a.open(a.toHost, s[:5], &m) {
		t.Error()
	}
}

func TestLinkEndToEnd(t *testing.T) {
	b1, b2 := newBroker(t), newBroker(t)
	t.Setenv("SOCCERCAST_RELAY", b1.url()+","+b2.url())
	host := newApp(t.TempDir(), "http://127.0.0.1:1")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(host.run(Cmd{Cmd: "team", Side: 0, Team: &Team{Name: "토트넘", Short: "토트넘", Color: "#112233"}}))
	host.linkStart()
	defer host.linkStop()
	code := host.linkCode

	mgr := newApp(t.TempDir(), "http://127.0.0.1:1")
	mgr.manager = true
	if mgr.managerRun(Cmd{Cmd: "event", Event: &Event{Kind: "goal"}}) == nil || mgr.managerRun(Cmd{Cmd: "linkJoin", S: "틀린 코드"}) == nil {
		t.Fatal("연결 전에는 보낼 수 없다")
	}
	sub := make(chan []byte, 64)
	mgr.subs[sub] = true
	must(mgr.managerRun(Cmd{Cmd: "linkJoin", S: strings.ToLower(code), Key: "민수"}))
	defer mgr.guestLeave()
	waitFor(t, "연결", func() bool { return mgr.guestNow().status() == "ok" })
	state := func() (s struct {
		Teams  []Team
		Score  [2]int
		Admin  bool
		Link   struct{ State string }
		Ver    string
		Now    int64
		View   View
		Lan    map[string]any
		Events []Event
	}) {
		json.Unmarshal(mgr.snapshot()["raw"].(json.RawMessage), &s)
		return
	}
	if s := state(); s.Teams[0].Name != "토트넘" || !s.Admin || s.Link.State != "ok" || s.Now < nowMs()-3000 || s.Now > nowMs()+3000 {
		t.Fatalf("%+v", s)
	}

	// 골, 득점자, 도움이 방송 프로그램에 한 번만 들어간다 (서버가 둘이라 두 번씩 온다)
	must(mgr.managerRun(Cmd{Cmd: "event", Event: &Event{Kind: "goal", Side: 0, Player: "손흥민", Assist: "존슨"}}))
	if sc := host.E.scores(); sc != [2]int{1, 0} || len(host.E.M.Events) != 1 || host.E.M.Events[0].Player != "손흥민" || host.E.M.Events[0].Assist != "존슨" {
		t.Fatal(sc, host.E.M.Events)
	}
	waitFor(t, "매니저 화면의 점수", func() bool { s := state(); return s.Score == [2]int{1, 0} && len(s.Events) == 1 })
	waitFor(t, "매니저 화면의 골 알림", func() bool {
		select {
		case m := <-sub:
			return bytes.HasPrefix(m, []byte("event: alert")) && bytes.Contains(m, []byte("손흥민"))
		default:
			return false
		}
	})
	if l := host.linkInfo(); l["names"].([]string)[0] != "민수" || l["log"].([]linkLog)[0].Text != "토트넘 골, 손흥민, 도움 존슨" || l["log"].([]linkLog)[0].Name != "민수" {
		t.Fatal(l)
	}
	must(mgr.managerRun(Cmd{Cmd: "scene", S: "board"}))
	if host.E.V.Scene != "board" {
		t.Fatal(host.E.V.Scene)
	}

	// 못 하는 일은 양쪽에서 막는다
	before := host.Cfg
	for _, c := range []string{"manual", "epl", "select", "demo", "source", "interval", "lan", "linkNew", "presetReset", "view", "refresh", "kitSave"} {
		if mgr.managerRun(Cmd{Cmd: c}) == nil {
			t.Error("막아야 한다", c)
		}
		if err := mgr.guestRun(Cmd{Cmd: c}); err == nil || !strings.Contains(err.Error(), "매니저") {
			t.Error("방송 쪽에서도 막아야 한다", c, err)
		}
	}
	if host.Cfg != before || host.E.scores() != [2]int{1, 0} {
		t.Fatal("설정이 바뀌었다")
	}
	if err := mgr.managerRun(Cmd{Cmd: "event", Event: &Event{Kind: "goal", Side: 7}}); err == nil {
		t.Error("잘못된 값의 이유가 돌아와야 한다")
	}

	// 골 창을 연 사이에 화면 읽기가 먼저 넣은 골은 두 번 들어가지 않고 득점자만 채운다
	must(host.run(Cmd{Cmd: "event", Event: &Event{Kind: "goal", Side: 0}}))
	must(mgr.managerRun(Cmd{Cmd: "event", N: 2, Event: &Event{Kind: "goal", Side: 0, Player: "쿨루셉스키"}}))
	if ev := host.E.lastGoal(0); host.E.scores() != [2]int{2, 0} || ev.Player != "쿨루셉스키" {
		t.Fatal(host.E.scores(), ev)
	}
	if mgr.managerRun(Cmd{Cmd: "event", N: 2, Event: &Event{Kind: "goal", Side: 0}}) == nil || host.E.scores() != [2]int{2, 0} {
		t.Fatal("같은 골이 두 번 들어갔다")
	}
	must(host.run(Cmd{Cmd: "deleteEvent", Key: host.E.lastGoal(0).Key}))

	// 엿들은 것을 그대로 다시 보내도 먹지 않는다. 이름과 점수는 그대로 보이지 않는다
	b1.mu.Lock()
	rec := append([][]byte{}, b1.got...)
	b1.mu.Unlock()
	for _, p := range rec {
		if bytes.Contains(p, []byte("손흥민")) || bytes.Contains(p, []byte("토트넘")) || bytes.Contains(p, []byte(strings.ReplaceAll(code, "-", ""))) {
			t.Fatal("암호화되지 않은 내용이 지나갔다")
		}
		_, q, _ := readPacket(bufio.NewReader(bytes.NewReader(p)))
		b2.forward(p, q)
	}
	time.Sleep(200 * time.Millisecond)
	if host.E.scores() != [2]int{1, 0} {
		t.Fatal("다시 보낸 명령이 먹었다", host.E.scores())
	}

	// 중계 서버 하나가 죽어도 이어진다
	b1.kill()
	must(mgr.managerRun(Cmd{Cmd: "event", Event: &Event{Kind: "yellow", Side: 1, Player: "로"}}))
	if len(host.E.M.Events) != 2 {
		t.Fatal(host.E.M.Events)
	}

	// 답이 끊기면 알려 주고, 다시 보낸 명령을 두 번 하지 않는다
	b2.mu.Lock()
	b2.drop = true
	b2.mu.Unlock()
	time.AfterFunc(2500*time.Millisecond, func() { b2.mu.Lock(); b2.drop = false; b2.mu.Unlock() })
	must(mgr.managerRun(Cmd{Cmd: "score", Side: 1, N: 1}))
	if host.E.scores() != [2]int{1, 1} {
		t.Fatal(host.E.scores())
	}

	// 방송 프로그램을 껐다 켜면 예전 명령은 버리고 다시 이어진다
	old := mgr.guestNow().sid
	host.linkStop()
	waitFor(t, "끊김", func() bool { return mgr.guestNow().status() == "lost" })
	if mgr.managerRun(Cmd{Cmd: "score", Side: 1, N: 1}) == nil {
		t.Fatal("끊겼을 때는 실패해야 한다")
	}
	host.linkStart()
	waitFor(t, "다시 연결", func() bool { return mgr.guestNow().status() == "ok" && mgr.guestNow().sid != old })
	for _, p := range rec {
		_, q, _ := readPacket(bufio.NewReader(bytes.NewReader(p)))
		b2.forward(p, q)
	}
	time.Sleep(200 * time.Millisecond)
	if host.E.scores() != [2]int{1, 1} {
		t.Fatal("예전 명령이 먹었다", host.E.scores())
	}

	// 코드를 새로 만들면 예전 매니저는 못 들어온다
	host.E.mu.Lock()
	host.linkCode = newCode()
	host.E.mu.Unlock()
	host.linkStart()
	waitFor(t, "내보냄", func() bool { return mgr.guestNow().status() == "lost" })
	if n := host.linkInfo()["names"].([]string); len(n) != 0 {
		t.Fatal(n)
	}
}

// 진짜 중계 서버로 해 보는 시험. SOCCERCAST_REAL=1 일 때만 돈다
func TestRealRelay(t *testing.T) {
	if os.Getenv("SOCCERCAST_REAL") == "" {
		t.Skip()
	}
	for _, s := range append(append([]string{}, relayServers...), strings.Join(relayServers, ",")) {
		t.Run(s, func(t *testing.T) {
			t.Setenv("SOCCERCAST_RELAY", s)
			host, mgr := newApp(t.TempDir(), "http://127.0.0.1:1"), newApp(t.TempDir(), "http://127.0.0.1:1")
			mgr.manager = true
			host.linkStart()
			defer host.linkStop()
			t0 := time.Now()
			mgr.managerRun(Cmd{Cmd: "linkJoin", S: host.linkCode, Key: "시험"})
			defer mgr.guestLeave()
			for mgr.guestNow().status() != "ok" {
				if time.Since(t0) > 40*time.Second {
					t.Fatal("연결되지 않음", mgr.guestNow().status(), host.hostNow().r.alive())
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Log("연결까지", time.Since(t0))
			for i := 1; i <= 12; i++ {
				t1 := time.Now()
				if err := mgr.managerRun(Cmd{Cmd: "event", Event: &Event{Kind: "goal", Side: 0, Player: "시험"}}); err != nil {
					t.Error(i, err)
				}
				t.Log("골이 들어갔다는 답까지", time.Since(t1))
				time.Sleep(8 * time.Second)
			}
			if sc := host.E.scores(); sc[0] != 12 {
				t.Error("골 12번 중", sc[0])
			}
		})
	}
}

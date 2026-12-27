package main

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

// 매니저 연결. 방송 프로그램(host)이 초대 코드를 만들고, 매니저 프로그램이 그 코드로 들어온다.
// 코드에서 암호 열쇠와 주소를 만든다. 코드를 모르면 내용을 볼 수도, 명령을 보낼 수도 없다.

// 매니저 프로그램으로 빌드할 때만 -X main.managerBuild=1 을 준다
var managerBuild string

const managerFile = "SoccerCast-Manager.exe"

// 말로 불러 주기 쉽게 헷갈리는 글자(I, O, 0, 1)는 뺐다
const (
	codeLen     = 8
	codeLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	codeDigits  = "23456789"
)

// 켤 때마다 새로 만드는 8자리. 영어와 숫자가 둘 이상씩 섞이게 한다
func newCode() string {
	b := make([]byte, codeLen)
	for {
		if _, err := rand.Read(b); err != nil {
			panic(err)
		}
		n := 0
		for i := range b { // 32글자라 치우치지 않는다
			b[i] = (codeLetters + codeDigits)[b[i]%32]
			if b[i] <= '9' {
				n++
			}
		}
		if n >= 2 && n <= codeLen-2 {
			return string(b)
		}
	}
}

func cleanCode(s string) (string, bool) {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(codeLetters+codeDigits, r) {
			return r
		}
		if r == '-' || r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return '?'
	}, strings.ToUpper(s))
	return s, len(s) == codeLen && !strings.Contains(s, "?")
}

// 코드가 짧으므로 열쇠를 만드는 데 일부러 시간이 걸리게 한다 (PBKDF2, SHA-256).
// 중계 서버를 지나는 것을 모아 두고 코드를 하나씩 넣어 보는 일을 막는다
func stretch(code string) []byte {
	h := hmac.New(sha256.New, []byte(code))
	h.Write([]byte("SoccerCast link v2\x00\x00\x00\x01"))
	u := h.Sum(nil)
	out := append([]byte{}, u...)
	for i := 1; i < 1_000_000; i++ {
		h.Reset()
		h.Write(u)
		u = h.Sum(u[:0])
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out
}

type channelKey struct {
	aead     cipher.AEAD
	toHost   string
	toOthers string
}

func keyOf(code string) channelKey {
	master := stretch(code)
	mac := func(label string) []byte {
		h := hmac.New(sha256.New, master)
		h.Write([]byte(label))
		return h.Sum(nil)
	}
	b, _ := aes.NewCipher(mac("key"))
	g, _ := cipher.NewGCM(b)
	base := "sc2/" + hex.EncodeToString(mac("topic")[:16])
	return channelKey{g, base + "/h", base + "/m"}
}

func (k channelKey) seal(topic string, v any) []byte {
	b, _ := json.Marshal(v)
	n := make([]byte, k.aead.NonceSize())
	rand.Read(n)
	return k.aead.Seal(n, n, b, []byte(topic))
}

func (k channelKey) open(topic string, b []byte, v any) bool {
	n := k.aead.NonceSize()
	if len(b) < n {
		return false
	}
	p, err := k.aead.Open(nil, b[:n], b[n:], []byte(topic))
	return err == nil && json.Unmarshal(p, v) == nil
}

type linkMsg struct {
	T     string          `json:"t"`
	Sid   string          `json:"sid,omitempty"` // 방송 프로그램이 켜질 때마다 바뀐다. 예전 명령을 다시 보내도 먹지 않는다
	Mid   string          `json:"mid,omitempty"`
	Name  string          `json:"name,omitempty"`
	ID    string          `json:"id,omitempty"`
	Seq   int64           `json:"seq,omitempty"`
	Now   int64           `json:"now,omitempty"`
	Z     []byte          `json:"z,omitempty"`
	Kind  string          `json:"kind,omitempty"`
	D     json.RawMessage `json:"d,omitempty"`
	Cmd   *Cmd            `json:"cmd,omitempty"`
	Err   string          `json:"err,omitempty"`
	Title string          `json:"title,omitempty"`
}

// 두 서버로 같은 것이 오므로 한 번만 받는다
type seenSet struct {
	mu   sync.Mutex
	m    map[string]bool
	list []string
}

func (s *seenSet) first(k string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]bool{}
	}
	if s.m[k] {
		return false
	}
	s.m[k] = true
	if s.list = append(s.list, k); len(s.list) > 2000 {
		delete(s.m, s.list[0])
		s.list = s.list[1:]
	}
	return true
}

func randID() string {
	b := make([]byte, 9)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func pack(b []byte) []byte {
	var w bytes.Buffer
	z, _ := gzip.NewWriterLevel(&w, gzip.BestCompression)
	z.Write(b)
	z.Close()
	return w.Bytes()
}

func unpack(b []byte) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(z, 1<<20))
}

// ---------- 방송 프로그램 쪽 ----------

type peer struct {
	Name string
	last time.Time
}

type linkLog struct {
	At   int64  `json:"at"`
	Name string `json:"name"`
	Text string `json:"text"`
}

type linkHost struct {
	mu    sync.Mutex
	r     *relay
	key   channelKey
	sid   string
	seq   int64
	last  []byte // 마지막으로 보낸 상태
	peers map[string]*peer
	acks  map[string]string // 처리한 명령과 그 결과
	order []string
	log   []linkLog
	seen  *seenSet
	kick  chan struct{}
	do    sync.Mutex // 명령은 온 차례대로 하나씩
}

// 매니저가 할 수 있는 일. 경기를 바꾸거나 설정을 만지는 것은 뺀다
var managerCmds = map[string]bool{"status": true, "clockToggle": true, "clockAdd": true, "clockSet": true, "added": true, "event": true, "setScorer": true, "deleteEvent": true, "replayAlert": true,
	"score": true, "pen": true, "penHide": true, "team": true, "lineup": true, "kit": true, "scene": true, "predAdd": true, "predDel": true, "predClose": true, "predClear": true, "predWinners": true}

const peerLife = 26 * time.Second

// 켜기, 끄기, 코드 바꾸기를 설정에 맞춘다
func (a *App) linkApply() {
	a.linkDo.Lock()
	defer a.linkDo.Unlock()
	a.E.mu.Lock()
	on := a.Cfg.Link
	a.E.mu.Unlock()
	if on {
		a.linkStart()
	} else {
		a.linkStop()
	}
	a.changed()
}

func (a *App) linkStart() {
	a.linkStop()
	a.E.mu.Lock()
	if a.linkCode == "" {
		a.linkCode = newCode()
	}
	code := a.linkCode
	a.E.mu.Unlock()
	h := &linkHost{key: keyOf(code), sid: randID(), peers: map[string]*peer{}, acks: map[string]string{}, seen: &seenSet{}, kick: make(chan struct{}, 1)}
	h.r = newRelay(h.key.toHost, func(b []byte) { a.hostGot(h, b) }, func() { go a.changed() })
	a.linkMu.Lock()
	a.host = h
	a.linkMu.Unlock()
	h.r.start(relayList())
	go a.hostLoop(h)
}

func (a *App) linkStop() {
	a.linkMu.Lock()
	h := a.host
	a.host = nil
	a.linkMu.Unlock()
	if h != nil {
		h.r.publish(h.key.toOthers, h.key.seal(h.key.toOthers, linkMsg{T: "bye", Sid: h.sid}))
		h.r.close()
	}
}

func (a *App) hostNow() *linkHost {
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	return a.host
}

func (h *linkHost) send(m linkMsg) {
	m.Sid = h.sid
	h.r.publish(h.key.toOthers, h.key.seal(h.key.toOthers, m))
}

func (h *linkHost) count() int {
	n := 0
	for _, p := range h.peers {
		if time.Since(p.last) < peerLife {
			n++
		}
	}
	return n
}

// 매니저에게 보일 상태. 주소, 저장한 설정처럼 필요 없는 것은 뺀다
func (a *App) shareState() []byte {
	var m map[string]json.RawMessage
	json.Unmarshal(a.ownState(), &m)
	for _, k := range []string{"now", "lan", "presets", "update", "autoUpdate", "canUpdate", "mascot", "seenVer", "own", "ver", "link", "replay", "test", "plan"} {
		delete(m, k)
	}
	b, _ := json.Marshal(m)
	return b
}

// 바뀐 것이 있을 때만 보낸다. force 면 새로 들어온 매니저를 위해 다시 보낸다
func (a *App) hostPush(h *linkHost, force bool) {
	b := a.shareState()
	h.mu.Lock()
	same := bytes.Equal(b, h.last)
	if h.count() == 0 || same && !force {
		h.mu.Unlock()
		return
	}
	if !same {
		h.seq++
		h.last = b
	}
	seq := h.seq
	h.mu.Unlock()
	h.send(linkMsg{T: "state", Seq: seq, Now: nowMs(), Z: pack(b)})
}

func (a *App) hostLoop(h *linkHost) {
	t := time.NewTicker(4 * time.Second)
	defer t.Stop()
	was := 0
	for {
		select {
		case <-h.r.stop:
			return
		case <-h.kick:
			time.Sleep(120 * time.Millisecond) // 잇달아 바뀐 것을 한 번에 보낸다
			a.hostPush(h, false)
		case <-t.C:
			h.mu.Lock()
			for id, p := range h.peers {
				if time.Since(p.last) >= peerLife {
					delete(h.peers, id)
				}
			}
			n := len(h.peers)
			h.mu.Unlock()
			if n != was {
				was = n
				a.changed()
			}
		}
	}
}

func (a *App) linkKick() {
	if h := a.hostNow(); h != nil {
		select {
		case h.kick <- struct{}{}:
		default:
		}
	}
}

func (a *App) hostGot(h *linkHost, b []byte) {
	var m linkMsg
	if !h.key.open(h.key.toHost, b, &m) || !h.seen.first(string(b[:12])) || m.Mid == "" {
		return
	}
	switch m.T {
	case "ping":
		h.mu.Lock()
		p, ok := h.peers[m.Mid]
		if !ok {
			if len(h.peers) >= 10 {
				h.mu.Unlock()
				return
			}
			p = &peer{}
			h.peers[m.Mid] = p
		}
		renamed := p.Name != clean(m.Name, 12)
		p.Name, p.last = clean(m.Name, 12), time.Now()
		fresh := m.Sid == h.sid && m.Seq == h.seq && h.seq > 0
		h.mu.Unlock()
		if fresh {
			h.mu.Lock()
			seq := h.seq
			h.mu.Unlock()
			h.send(linkMsg{T: "pong", Seq: seq, Now: nowMs()})
		} else {
			a.hostPush(h, true)
		}
		if !ok || renamed {
			a.changed()
		}
	case "bye":
		h.mu.Lock()
		delete(h.peers, m.Mid)
		h.mu.Unlock()
		a.changed()
	case "cmd":
		if m.Sid != h.sid || m.ID == "" || m.Cmd == nil {
			return
		}
		go a.hostRun(h, m)
	}
}

func (a *App) hostRun(h *linkHost, m linkMsg) {
	h.do.Lock()
	defer h.do.Unlock()
	h.mu.Lock()
	res, done := h.acks[m.ID]
	h.mu.Unlock()
	if !done { // 답이 늦어 다시 보낸 명령은 한 번만 한다
		if !managerCmds[m.Cmd.Cmd] {
			res = "매니저 프로그램에서는 할 수 없습니다"
		} else {
			text := a.describe(*m.Cmd)
			if err := a.run(*m.Cmd); err != nil {
				res = err.Error()
			} else {
				l := linkLog{nowMs(), clean(m.Name, 12), text}
				h.mu.Lock()
				if h.log = append(h.log, l); len(h.log) > 30 {
					h.log = h.log[1:]
				}
				h.mu.Unlock()
				a.changed()
				a.send("mgr", l)
			}
		}
		h.mu.Lock()
		h.acks[m.ID] = res
		if h.order = append(h.order, m.ID); len(h.order) > 300 {
			delete(h.acks, h.order[0])
			h.order = h.order[1:]
		}
		h.mu.Unlock()
	}
	h.send(linkMsg{T: "ack", ID: m.ID, Err: res})
}

// 매니저가 한 일을 방송인에게 보여 줄 말로 적는다
func (a *App) describe(c Cmd) string {
	a.E.mu.Lock()
	defer a.E.mu.Unlock()
	side := c.Side
	if c.Event != nil {
		side = c.Event.Side
	}
	team := ""
	if side == 0 || side == 1 {
		team = a.E.M.Teams[side].Short
		if team == "" {
			team = a.E.M.Teams[side].Name
		}
	}
	// 목록에서 고른 선수는 번호만 온다
	name := func(typed string, id int) string {
		if c.Event != nil && id != 0 {
			if p := a.E.findPlayer(a.E.playerSide(*c.Event), id); p != nil {
				return p.Name
			}
		}
		return clean(typed, 30)
	}
	who, as := "", ""
	if c.Event != nil {
		if who = name(c.Event.Player, c.Event.PID); who != "" {
			who = ", " + who
		}
		as = name(c.Event.Assist, c.Event.AID)
	}
	switch c.Cmd {
	case "event":
		if c.Event == nil {
			return ""
		}
		k := map[string]string{"goal": "골", "pen": "페널티킥 골", "own": "자책골", "penmiss": "페널티킥 실축", "yellow": "경고", "red": "퇴장", "sub": "교체", "var": "VAR"}[c.Event.Kind]
		if as != "" {
			who += map[bool]string{true: ", 들어온 선수 ", false: ", 도움 "}[c.Event.Kind == "sub"] + as
		}
		return team + " " + k + who
	case "setScorer":
		if as != "" {
			who += ", 도움 " + as
		}
		return "득점자 입력" + who
	case "deleteEvent":
		return "기록 지우기"
	case "replayAlert":
		return "알림 다시 띄우기"
	case "score":
		return team + " 점수 " + map[bool]string{true: "+1", false: "-1"}[c.N > 0]
	case "status":
		return "경기 상태 바꾸기"
	case "clockToggle", "clockAdd", "clockSet", "added":
		return "시계 맞추기"
	case "pen", "penHide":
		return "승부차기 점수"
	case "team":
		return team + " 팀 정보 고치기"
	case "lineup":
		return team + " 라인업 고치기"
	case "kit":
		return team + " 유니폼 바꾸기"
	case "scene":
		return "방송 화면 바꾸기"
	}
	return "승부 예측"
}

// ---------- 매니저 프로그램 쪽 ----------

type linkGuest struct {
	mu    sync.Mutex
	r     *relay
	key   channelKey
	mid   string
	name  string
	sid   string
	seq   int64
	state map[string]json.RawMessage
	skew  int64 // 방송 컴퓨터의 시계 - 이 컴퓨터의 시계
	heard time.Time
	bye   bool
	began time.Time
	wait  map[string]chan string
	seen  *seenSet
}

func (a *App) guestNow() *linkGuest {
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	return a.guest
}

func (a *App) guestJoin(code, name string) {
	a.linkDo.Lock()
	defer a.linkDo.Unlock()
	a.guestLeave()
	g := &linkGuest{began: time.Now(), key: keyOf(code), mid: randID(), name: clean(name, 12), wait: map[string]chan string{}, seen: &seenSet{}}
	g.r = newRelay(g.key.toOthers, func(b []byte) { a.guestGot(g, b) }, func() {
		go func() { g.ping(); a.changed() }()
	})
	a.linkMu.Lock()
	a.guest = g
	a.linkMu.Unlock()
	g.r.start(relayList())
	go func() {
		was := ""
		for i := 0; ; i++ {
			select {
			case <-g.r.stop:
				return
			case <-time.After(2 * time.Second):
			}
			s := g.status()
			if s != was {
				was = s
				a.changed()
			}
			if s != "ok" || i%4 == 0 {
				g.ping()
			}
		}
	}()
}

func (a *App) guestLeave() {
	a.linkMu.Lock()
	g := a.guest
	a.guest = nil
	a.linkMu.Unlock()
	if g != nil {
		g.send(linkMsg{T: "bye"})
		g.r.close()
	}
}

func (g *linkGuest) send(m linkMsg) int {
	g.mu.Lock()
	m.Mid, m.Name = g.mid, g.name
	g.mu.Unlock()
	return g.r.publish(g.key.toHost, g.key.seal(g.key.toHost, m))
}

func (g *linkGuest) ping() {
	g.mu.Lock()
	m := linkMsg{T: "ping", Sid: g.sid, Seq: g.seq}
	g.mu.Unlock()
	g.send(m)
}

// net: 인터넷 연결 중, find: 방송을 찾는 중, none: 그 코드의 방송이 없음, ok: 연결됨, lost: 끊김
func (g *linkGuest) status() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.r.alive() == 0:
		return "net"
	case g.state == nil && time.Since(g.began) > 12*time.Second:
		return "none"
	case g.state == nil:
		return "find"
	case g.bye || time.Since(g.heard) > 20*time.Second:
		return "lost"
	}
	return "ok"
}

func (a *App) guestGot(g *linkGuest, b []byte) {
	var m linkMsg
	if !g.key.open(g.key.toOthers, b, &m) || !g.seen.first(string(b[:12])) {
		return
	}
	g.mu.Lock()
	if g.sid != "" && m.Sid != g.sid && (m.T == "bye" || m.T == "ack" || m.T == "alert" || m.T == "pong") { // 다시 켜기 전의 것이 늦게 왔다
		g.mu.Unlock()
		return
	}
	g.heard, g.bye = time.Now(), m.T == "bye"
	switch m.T {
	case "state":
		z, err := unpack(m.Z)
		var st map[string]json.RawMessage
		if err != nil || json.Unmarshal(z, &st) != nil || m.Sid == g.sid && m.Seq < g.seq {
			g.mu.Unlock()
			return
		}
		g.sid, g.seq, g.state, g.skew = m.Sid, m.Seq, st, m.Now-nowMs()
		g.mu.Unlock()
		var t [2]Team
		if json.Unmarshal(st["teams"], &t) == nil {
			a.E.mu.Lock()
			a.E.M.Teams = t
			a.E.mu.Unlock()
		}
		a.changed()
		return
	case "pong":
		behind := m.Seq != g.seq
		g.mu.Unlock()
		if behind {
			g.ping()
		}
		return
	case "ack":
		c := g.wait[m.ID]
		delete(g.wait, m.ID)
		g.mu.Unlock()
		if c != nil {
			c <- m.Err
		}
		return
	case "alert":
		g.mu.Unlock()
		a.send("alert", m.D)
		return
	}
	g.mu.Unlock()
	a.changed()
}

// 방송 프로그램에 시키고 답을 기다린다
func (a *App) guestRun(c Cmd) error {
	g := a.guestNow()
	if g == nil {
		return errors.New("먼저 방송 연결에서 초대 코드를 넣으세요")
	}
	if s := g.status(); s != "ok" {
		return errors.New(map[string]string{"net": "인터넷에 연결되지 않아 보내지 못했습니다", "find": "아직 방송 프로그램을 찾지 못했습니다", "none": "이 초대 코드의 방송이 없습니다. 코드를 확인하세요", "lost": "방송 프로그램과 연결이 끊겨 보내지 못했습니다"}[s])
	}
	id, ch := randID(), make(chan string, 1)
	g.mu.Lock()
	sid := g.sid
	g.wait[id] = ch
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		delete(g.wait, id)
		g.mu.Unlock()
	}()
	for try := 0; try < 4; try++ {
		g.send(linkMsg{T: "cmd", Sid: sid, ID: id, Cmd: &c})
		select {
		case e := <-ch:
			if e != "" {
				return errors.New(e)
			}
			return nil
		case <-time.After(1800 * time.Millisecond):
		}
	}
	return errors.New("방송 프로그램이 답하지 않습니다. 방송 화면에 들어갔는지 확인하고 다시 누르세요")
}

func (a *App) managerRun(c Cmd) error {
	switch c.Cmd {
	case "notesSeen", "autoUpdate", "discord", "updCheck":
		return a.run(c)
	case "linkJoin":
		code, ok := cleanCode(c.S)
		if !ok {
			return errors.New("초대 코드는 영어와 숫자 8자리입니다. 방송인에게 받은 코드를 다시 확인하세요")
		}
		a.E.mu.Lock()
		a.Cfg.LinkCode, a.Cfg.LinkName, a.Cfg.LinkAt = code, clean(c.Key, 12), nowMs()
		err := a.save("config.json", a.Cfg)
		name := a.Cfg.LinkName
		a.E.mu.Unlock()
		a.guestJoin(code, name)
		return err
	case "linkLeave":
		a.guestLeave()
		a.E.mu.Lock()
		defer a.E.mu.Unlock()
		a.Cfg.LinkCode = ""
		return a.save("config.json", a.Cfg)
	}
	if !managerCmds[c.Cmd] {
		return errors.New("매니저 프로그램에서는 할 수 없습니다")
	}
	return a.guestRun(c)
}

// 받아 온 방송 상태에 이 프로그램의 정보를 얹는다
func (a *App) managerState(own []byte) []byte {
	var m map[string]json.RawMessage
	json.Unmarshal(own, &m)
	set := func(k string, v any) { b, _ := json.Marshal(v); m[k] = b }
	st, has := "off", false
	if g := a.guestNow(); g != nil {
		st = g.status()
		g.mu.Lock()
		for k, v := range g.state {
			m[k] = v
		}
		if g.state != nil {
			set("now", nowMs()+g.skew)
			has = true
		}
		g.mu.Unlock()
	}
	set("admin", true)
	a.E.mu.Lock()
	set("link", map[string]any{"state": st, "name": a.Cfg.LinkName, "has": has})
	a.E.mu.Unlock()
	b, _ := json.Marshal(m)
	return b
}

// 조작판에 보일 연결 상태. 코드는 넣지 않는다 (방송 화면 쪽으로도 나가는 자료라서)
func (a *App) linkInfo() map[string]any {
	h := a.hostNow()
	if h == nil {
		return map[string]any{"on": false}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	names := []string{}
	for _, p := range h.peers {
		if time.Since(p.last) < peerLife {
			n := p.Name
			if n == "" {
				n = "매니저"
			}
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return map[string]any{"on": true, "net": h.r.alive() > 0, "names": names, "log": append([]linkLog{}, h.log...)}
}

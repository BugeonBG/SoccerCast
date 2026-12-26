package main

import (
	"bufio"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// 서로 다른 집에 있는 두 프로그램을 이어 주는 공개 중계 서버(MQTT 3.1.1).
// 공유기 설정 없이 양쪽 모두 밖으로 접속만 한다. 여러 곳에 동시에 붙어서 한 곳이 멈춰도 이어진다.
// 누구나 쓰는 서버이므로 내용은 link.go 에서 모두 암호화해 보낸다.
var relayServers = []string{"tls://broker.emqx.io:8883", "tls://broker.hivemq.com:8883"}

func relayList() []string {
	if v := os.Getenv("SOCCERCAST_RELAY"); v != "" { // 시험용
		return strings.Split(v, ",")
	}
	return relayServers
}

type relay struct {
	sub  string
	on   func([]byte)
	up   func() // 연결 상태가 바뀌었다
	stop chan struct{}
	once sync.Once

	mu    sync.Mutex
	conns map[string]*mqttConn
}

type mqttConn struct {
	c  net.Conn
	mu sync.Mutex
}

func (m *mqttConn) write(b []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.c.SetWriteDeadline(time.Now().Add(6 * time.Second))
	_, err := m.c.Write(b)
	return err
}

func newRelay(sub string, on func([]byte), up func()) *relay {
	return &relay{sub: sub, on: on, up: up, stop: make(chan struct{}), conns: map[string]*mqttConn{}}
}

func (r *relay) start(servers []string) {
	for _, s := range servers {
		go r.keep(s)
	}
}

func (r *relay) close() {
	r.once.Do(func() { close(r.stop) })
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.conns {
		c.c.Close()
	}
}

func (r *relay) alive() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.conns)
}

// 붙어 있는 모든 서버로 보낸다. 받는 쪽이 겹친 것을 거른다
func (r *relay) publish(topic string, b []byte) int {
	r.mu.Lock()
	l := []*mqttConn{}
	for _, c := range r.conns {
		l = append(l, c)
	}
	r.mu.Unlock()
	p := packet(0x30, append(mqttStr(topic), b...))
	var wg sync.WaitGroup
	var mu sync.Mutex
	n := 0
	for _, c := range l {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c.write(p) == nil {
				mu.Lock()
				n++
				mu.Unlock()
			} else {
				c.c.Close()
			}
		}()
	}
	wg.Wait()
	return n
}

func (r *relay) keep(server string) {
	wait := time.Second
	for {
		began := time.Now()
		r.session(server)
		if time.Since(began) > time.Minute {
			wait = time.Second
		}
		select {
		case <-r.stop:
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 30*time.Second)
	}
}

func mqttStr(s string) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...)
}

func packet(head byte, body []byte) []byte {
	out := []byte{head}
	for n := len(body); ; {
		d := byte(n % 128)
		if n /= 128; n > 0 {
			out = append(out, d|0x80)
			continue
		}
		return append(append(out, d), body...)
	}
}

func readPacket(r *bufio.Reader) (byte, []byte, error) {
	h, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n, shift := 0, 0
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		n |= int(b&127) << shift
		if b < 128 {
			break
		}
		if shift += 7; shift > 21 {
			return 0, nil, errors.New("길이가 잘못되었습니다")
		}
	}
	if n > 1<<20 {
		return 0, nil, errors.New("너무 큽니다")
	}
	b := make([]byte, n)
	_, err = io.ReadFull(r, b)
	return h, b, err
}

func (r *relay) session(server string) error {
	u, err := url.Parse(server)
	if err != nil {
		return err
	}
	d := &net.Dialer{Timeout: 8 * time.Second}
	var c net.Conn
	if u.Scheme == "tls" {
		c, err = tls.DialWithDialer(d, "tcp", u.Host, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
	} else {
		c, err = d.Dial("tcp", u.Host)
	}
	if err != nil {
		return err
	}
	defer c.Close()
	id := make([]byte, 8)
	rand.Read(id)
	m := &mqttConn{c: c}
	const alive = 30
	hello := append(mqttStr("MQTT"), 4, 2, 0, alive)
	if err := m.write(packet(0x10, append(hello, mqttStr("sc"+hex.EncodeToString(id))...))); err != nil {
		return err
	}
	br := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	h, b, err := readPacket(br)
	if err != nil {
		return err
	}
	if h>>4 != 2 || len(b) != 2 || b[1] != 0 {
		return errors.New("중계 서버가 거절했습니다")
	}
	if err := m.write(packet(0x82, append(append([]byte{0, 1}, mqttStr(r.sub)...), 0))); err != nil {
		return err
	}
	if h, b, err = readPacket(br); err != nil {
		return err
	}
	if h>>4 != 9 || len(b) != 3 || b[2] > 2 {
		return errors.New("중계 서버가 구독을 거절했습니다")
	}
	r.mu.Lock()
	select {
	case <-r.stop:
		r.mu.Unlock()
		return nil
	default:
	}
	r.conns[server] = m
	r.mu.Unlock()
	r.up()
	done := make(chan struct{})
	defer func() {
		close(done)
		r.mu.Lock()
		delete(r.conns, server)
		r.mu.Unlock()
		r.up()
	}()
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if m.write([]byte{0xC0, 0}) != nil {
					c.Close()
					return
				}
			}
		}
	}()
	for {
		c.SetReadDeadline(time.Now().Add(45 * time.Second))
		h, b, err := readPacket(br)
		if err != nil {
			return err
		}
		if h>>4 != 3 || len(b) < 2 {
			continue
		}
		n := int(binary.BigEndian.Uint16(b)) + 2
		if h&6 != 0 { // QoS 0 으로만 구독했다
			n += 2
		}
		if len(b) > n {
			r.on(b[n:])
		}
	}
}

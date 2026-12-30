// Package core is Wifihole's engine: it finds devices on the local network and moves
// files between them. It uses only the Go standard library and never contacts the internet.
package core

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	Port      = 47810
	proto     = 1
	chunk     = 256 << 10
	maxFiles  = 20000
	maxFrame  = 8 << 20
	peerTTL   = 13 * time.Second
	helloGap  = 4 * time.Second
	idleLimit = 30 * time.Second
	askLimit  = 2 * time.Minute
)

type Peer struct {
	ID   string `json:"id"` // certificate fingerprint
	Name string `json:"name"`
	OS   string `json:"os"`
	Addr string `json:"addr"`
	Port int    `json:"port"`
	seen time.Time
	udp  int
}

type Transfer struct {
	ID      string   `json:"id"`
	Dir     string   `json:"dir"` // in, out
	Peer    string   `json:"peer"`
	PeerOS  string   `json:"peerOS"`
	PeerID  string   `json:"peerID"`
	Code    string   `json:"code"`
	Title   string   `json:"title"`
	Names   []string `json:"names"`
	Count   int      `json:"count"`
	Total   int64    `json:"total"`
	Done    int64    `json:"done"`
	State   string   `json:"state"` // connecting, waiting, active, done, declined, stopped, failed
	Error   string   `json:"error"`
	Paths   []string `json:"paths"`
	Started int64    `json:"started"`
}

func (t Transfer) Finished() bool {
	return t.State == "done" || t.State == "declined" || t.State == "stopped" || t.State == "failed"
}

type Events struct {
	Peers    func([]Peer)
	Transfer func(Transfer)
	Notice   func(string) // "" clears it
}

type hello struct {
	App  string `json:"app"`
	V    int    `json:"v"`
	Type string `json:"type"` // hello, here, bye
	Name string `json:"name"`
	OS   string `json:"os"`
	Port int    `json:"port"`
	FP   string `json:"fp"`
}

type Engine struct {
	dir  string
	ev   Events
	cert tls.Certificate
	fp   string

	mu      sync.Mutex
	set     Settings
	peers   map[string]*Peer
	live    map[string]*live
	pending int
	notice  string
	closed  bool

	udp  *net.UDPConn
	tcp  net.Listener
	port int

	// test hooks
	testLoopback bool
	testTargets  []*net.UDPAddr
	udpPort      int
}

type live struct {
	t      Transfer
	conn   net.Conn
	answer chan bool
	ended  bool
	last   time.Time
}

func New(dir string, ev Events) (*Engine, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	c, err := loadIdentity(dir)
	if err != nil {
		return nil, err
	}
	e := &Engine{dir: dir, ev: ev, cert: c, fp: Fingerprint(c.Certificate[0]),
		set: loadSettings(dir), peers: map[string]*Peer{}, live: map[string]*live{}, udpPort: Port}
	if e.set.Name == "" {
		h, _ := os.Hostname()
		h = strings.TrimSuffix(strings.TrimSuffix(h, ".local"), ".lan")
		if h == "" {
			h = "My computer"
		}
		e.set.Name = shortName(h)
	}
	if e.set.Folder == "" {
		home, _ := os.UserHomeDir()
		e.set.Folder = filepath.Join(home, "Downloads", "Wifihole")
	}
	return e, nil
}

// TestMode lets the automated tests run several devices on one machine.
func (e *Engine) TestMode(udpPort int, targets []int) {
	e.testLoopback, e.udpPort = true, udpPort
	for _, p := range targets {
		e.testTargets = append(e.testTargets, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: p})
	}
}

func (e *Engine) Start() error {
	u, err := net.ListenUDP("udp4", &net.UDPAddr{Port: e.udpPort})
	if err != nil {
		return errors.New("Wifihole is already running, or another app is using its port")
	}
	l, err := net.Listen("tcp4", ":"+itoa(e.udpPort))
	if err != nil {
		if l, err = net.Listen("tcp4", ":0"); err != nil {
			u.Close()
			return err
		}
	}
	e.udp, e.tcp, e.port = u, l, l.Addr().(*net.TCPAddr).Port
	go e.listenUDP()
	go e.listenTCP()
	go e.beat()
	return nil
}

func (e *Engine) Close() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	vis := e.set.Visible
	var conns []net.Conn
	for _, l := range e.live {
		if l.conn != nil {
			conns = append(conns, l.conn)
		}
	}
	e.mu.Unlock()
	if vis {
		e.shout("bye", false)
	}
	for _, c := range conns {
		c.Close()
	}
	if e.udp != nil {
		e.udp.Close()
	}
	if e.tcp != nil {
		e.tcp.Close()
	}
}

func osName() string {
	switch runtime.GOOS {
	case "darwin":
		return "mac"
	case "windows":
		return "windows"
	}
	return "linux"
}

func shortName(s string) string {
	s = strings.ReplaceAll(cleanName(s), "_", " ")
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

func (e *Engine) packet(kind string) []byte {
	e.mu.Lock()
	h := hello{"wifihole", proto, kind, e.set.Name, osName(), e.port, e.fp}
	e.mu.Unlock()
	b, _ := json.Marshal(h)
	return b
}

func (e *Engine) shout(kind string, wide bool) {
	if e.udp == nil {
		return // not started yet
	}
	b := e.packet(kind)
	nets := e.localNets()
	var fail error
	sent := false
	for _, n := range nets {
		if n.IP.IsLoopback() {
			continue
		}
		if _, err := e.udp.WriteToUDP(b, &net.UDPAddr{IP: broadcastOf(n), Port: Port}); err != nil {
			fail = err
		} else {
			sent = true
		}
		if wide {
			for i, ip := range sweep(n) {
				_, _ = e.udp.WriteToUDP(b, &net.UDPAddr{IP: ip, Port: Port})
				if i%32 == 31 {
					time.Sleep(5 * time.Millisecond)
				}
			}
		}
	}
	// Devices found by the wide search may never hear a broadcast, so keep talking to them directly.
	for _, p := range e.Peers() {
		if ip := net.ParseIP(p.Addr); p.udp > 0 && onLAN(ip, nets) {
			_, _ = e.udp.WriteToUDP(b, &net.UDPAddr{IP: ip, Port: p.udp})
		}
	}
	for _, t := range e.testTargets {
		_, _ = e.udp.WriteToUDP(b, t)
		sent = true
	}
	msg := ""
	if len(nets) == 0 {
		msg = "Not connected to a network. Join your Wi-Fi to see other devices."
	} else if !sent && fail != nil && runtime.GOOS == "darwin" && errors.Is(fail, syscall.EHOSTUNREACH) {
		msg = "macOS is blocking Wifihole from the Wi-Fi. Turn it on in System Settings > Privacy & Security > Local Network."
	}
	e.setNotice(msg)
}

func (e *Engine) setNotice(m string) {
	e.mu.Lock()
	same := e.notice == m || e.closed
	e.notice = m
	e.mu.Unlock()
	if !same && e.ev.Notice != nil {
		e.ev.Notice(m)
	}
}

func (e *Engine) beat() {
	for i := 0; ; i++ {
		e.mu.Lock()
		vis, closed := e.set.Visible, e.closed
		e.mu.Unlock()
		if closed {
			return
		}
		if vis {
			e.shout("hello", i == 0)
		} else if len(e.localNets()) == 0 {
			e.setNotice("Not connected to a network. Join your Wi-Fi to see other devices.")
		} else {
			e.setNotice("")
		}
		e.expire()
		time.Sleep(helloGap)
	}
}

// Refresh asks every address on the network directly, for routers that drop broadcasts.
func (e *Engine) Refresh() {
	e.mu.Lock()
	vis := e.set.Visible
	e.mu.Unlock()
	if vis {
		go e.shout("hello", true)
	}
}

func (e *Engine) expire() {
	nets := e.localNets()
	e.mu.Lock()
	changed := false
	for id, p := range e.peers {
		if time.Since(p.seen) > peerTTL || !onLAN(net.ParseIP(p.Addr), nets) {
			delete(e.peers, id)
			changed = true
		}
	}
	e.mu.Unlock()
	if changed {
		e.sendPeers()
	}
}

func (e *Engine) Peers() []Peer {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Peer, 0, len(e.peers))
	for _, p := range e.peers {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (e *Engine) sendPeers() {
	if e.ev.Peers != nil {
		e.ev.Peers(e.Peers())
	}
}

func (e *Engine) listenUDP() {
	buf := make([]byte, 2048)
	for {
		n, from, err := e.udp.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(20 * time.Millisecond) // Windows reports unreachable hosts here
			continue
		}
		var h hello
		if json.Unmarshal(buf[:n], &h) != nil || h.App != "wifihole" || h.V != proto || h.FP == e.fp ||
			len(h.FP) != 64 || h.Port < 1 || h.Port > 65535 || !onLAN(from.IP, e.localNets()) {
			continue
		}
		e.mu.Lock()
		old := e.peers[h.FP]
		if h.Type == "bye" {
			if old != nil && old.Addr == from.IP.String() {
				delete(e.peers, h.FP)
			}
			e.mu.Unlock()
			e.sendPeers()
			continue
		}
		if old == nil && len(e.peers) >= 100 {
			e.mu.Unlock()
			continue
		}
		p := &Peer{h.FP, shortName(h.Name), osLabel(h.OS), from.IP.String(), h.Port, time.Now(), from.Port}
		changed := old == nil || old.Name != p.Name || old.Addr != p.Addr || old.Port != p.Port
		e.peers[h.FP] = p
		vis := e.set.Visible
		e.mu.Unlock()
		if changed {
			e.sendPeers()
		}
		if h.Type == "hello" && vis {
			_, _ = e.udp.WriteToUDP(e.packet("here"), from)
		}
	}
}

func osLabel(s string) string {
	switch s {
	case "mac", "windows", "android", "linux":
		return s
	}
	return "other"
}

func (e *Engine) Settings() Settings {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.set
	s.Trusted = map[string]string{}
	for k, v := range e.set.Trusted {
		s.Trusted[k] = v
	}
	return s
}

func (e *Engine) change(f func(*Settings)) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	f(&e.set)
	return saveSettings(e.dir, e.set)
}

func (e *Engine) SetName(n string) error {
	if strings.TrimSpace(n) == "" {
		return errors.New("give this device a name")
	}
	err := e.change(func(s *Settings) { s.Name = shortName(n) })
	e.Refresh()
	return err
}

func (e *Engine) SetFolder(f string) error { return e.change(func(s *Settings) { s.Folder = f }) }

func (e *Engine) SetVisible(v bool) error {
	err := e.change(func(s *Settings) { s.Visible = v })
	if v {
		go e.shout("hello", true)
	} else {
		go e.shout("bye", false)
	}
	return err
}

func (e *Engine) Untrust(fp string) error {
	return e.change(func(s *Settings) { delete(s.Trusted, fp) })
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// Package core is Wifihole's engine: it finds your own devices on the local network and
// moves files between them. It uses only the Go standard library and never contacts the
// internet.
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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	Port      = 47810
	proto     = 2
	chunk     = 256 << 10
	maxFiles  = 20000
	maxFrame  = 8 << 20
	peerTTL   = 13 * time.Second
	helloGap  = 4 * time.Second
	idleLimit = 30 * time.Second
	fresh     = 10 * time.Minute
	waitBack  = 10 * time.Minute // how long a broken transfer waits for the other device
)

// Device is one of my other devices, as the window shows it.
type Device struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	OS     string `json:"os"`
	Online bool   `json:"online"`
}

type Peer struct {
	ID, Name, OS, Addr string
	Port, udp          int
	key                string // the circle key it uses right now
	seen, synced       time.Time
}

type Transfer struct {
	ID      string   `json:"id"`
	Seq     int64    `json:"seq"` // later news has a higher number
	Dir     string   `json:"dir"` // in, out
	Peer    string   `json:"peer"`
	PeerID  string   `json:"peerID"`
	Title   string   `json:"title"`
	Count   int      `json:"count"`
	Total   int64    `json:"total"`
	Done    int64    `json:"done"`
	State   string   `json:"state"` // connecting, active, paused, done, stopped, failed
	Error   string   `json:"error"`
	Paths   []string `json:"paths"`
	Resumed int64    `json:"resumed"` // bytes that did not have to be sent again
}

func (t Transfer) Finished() bool {
	return t.State == "done" || t.State == "stopped" || t.State == "failed"
}

type Events struct {
	Devices  func([]Device)
	Transfer func(Transfer)
	Pair     func(PairState)
	Notice   func(string) // "" clears it
}

type beacon struct {
	Type  string `json:"t"` // hello, here, bye
	FP    string `json:"fp"`
	Name  string `json:"name"`
	OS    string `json:"os"`
	Port  int    `json:"port"`
	Time  int64  `json:"time"`
	State string `json:"state"`
}

type Engine struct {
	dir string
	ev  Events

	mu      sync.Mutex
	cert    tls.Certificate
	fp      string
	set     Settings
	circle  *Circle
	peers   map[string]*Peer
	live    map[string]*live
	parked  map[string]*parked
	refused map[string]time.Time // transfers I cancelled, by key
	sent    map[string]outbox
	pair    *pairing
	pending int
	seq     int64
	notice  string
	closed  bool
	udp     *net.UDPConn
	tcp     net.Listener
	port    int

	// test hooks
	testLoopback bool
	testTargets  []*net.UDPAddr
	udpPort      int
	testFree     int64
	comeBack     time.Duration
}

func New(dir string, ev Events) (*Engine, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	c, err := loadIdentity(dir)
	if err != nil {
		return nil, err
	}
	e := &Engine{dir: dir, ev: ev, cert: c, fp: Fingerprint(c.Certificate[0]), set: loadSettings(dir), circle: loadCircle(dir),
		peers: map[string]*Peer{}, live: map[string]*live{}, parked: map[string]*parked{}, refused: map[string]time.Time{},
		sent: map[string]outbox{}, udpPort: Port, comeBack: waitBack}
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
	l, err := net.Listen("tcp4", ":"+strconv.Itoa(e.udpPort))
	if err != nil {
		if l, err = net.Listen("tcp4", ":0"); err != nil {
			u.Close()
			return err
		}
	}
	e.mu.Lock()
	e.udp, e.tcp, e.port = u, l, l.Addr().(*net.TCPAddr).Port
	folder := e.set.Folder
	e.mu.Unlock()
	go cleanJobs(folder)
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
	e.pair = nil
	var conns []net.Conn
	for _, l := range e.live {
		if l.conn != nil {
			conns = append(conns, l.conn)
		}
	}
	e.mu.Unlock()
	e.shout("bye", false)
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

func osLabel(s string) string {
	switch s {
	case "mac", "windows", "android", "linux":
		return s
	}
	return "other"
}

func shortName(s string) string {
	s = strings.ReplaceAll(cleanName(s), "_", " ")
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

func (e *Engine) me() (tls.Certificate, string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cert, e.fp, e.set.Name
}

func (e *Engine) packet(kind string) []byte {
	e.mu.Lock()
	if e.circle == nil {
		e.mu.Unlock()
		return nil
	}
	b, _ := json.Marshal(beacon{kind, e.fp, e.set.Name, osName(), e.port, time.Now().UnixMilli(), e.circle.digest()})
	key := e.circle.Key
	e.mu.Unlock()
	return seal(key, b)
}

// spread sends one packet to the whole network: by broadcast, and with wide also to each
// address in turn, for routers that drop broadcasts.
func (e *Engine) spread(b []byte, wide bool) (nets int, fail error) {
	l := e.localNets()
	sent := false
	for _, n := range l {
		if n.IP.IsLoopback() {
			continue
		}
		if _, err := e.udp.WriteToUDP(b, &net.UDPAddr{IP: broadcastOf(n), Port: Port}); err != nil {
			fail = err
		} else {
			sent = true
		}
		if !wide {
			continue
		}
		for i, ip := range sweep(n) {
			_, _ = e.udp.WriteToUDP(b, &net.UDPAddr{IP: ip, Port: Port})
			if i%32 == 31 {
				time.Sleep(5 * time.Millisecond)
			}
		}
	}
	e.mu.Lock()
	t := e.testTargets
	e.mu.Unlock()
	for _, a := range t {
		_, _ = e.udp.WriteToUDP(b, a)
		sent = true
	}
	if sent {
		fail = nil
	}
	return len(l), fail
}

func (e *Engine) shout(kind string, wide bool) {
	b := e.packet(kind)
	if b == nil || e.udp == nil {
		return // nothing paired yet: stay silent
	}
	nets := e.localNets()
	// Devices found by the wide search may never hear a broadcast, so keep talking to them directly.
	e.mu.Lock()
	var direct []*net.UDPAddr
	for _, p := range e.peers {
		if ip := net.ParseIP(p.Addr); p.udp > 0 && onLAN(ip, nets) {
			direct = append(direct, &net.UDPAddr{IP: ip, Port: p.udp})
		}
	}
	e.mu.Unlock()
	for _, a := range direct {
		_, _ = e.udp.WriteToUDP(b, a)
	}
	e.network(e.spread(b, wide))
}

func (e *Engine) network(nets int, fail error) {
	m := ""
	if nets == 0 {
		m = "Not connected to a network. Join your Wi-Fi to reach your devices."
	} else if fail != nil && runtime.GOOS == "darwin" && errors.Is(fail, syscall.EHOSTUNREACH) {
		m = "macOS is blocking Wifihole from the Wi-Fi. Turn it on in System Settings > Privacy & Security > Local Network."
	}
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
		closed, paired, missing := e.closed, e.circle != nil, false
		if paired {
			missing = len(e.peers) < len(e.circle.Members)-1
		}
		e.mu.Unlock()
		if closed {
			return
		}
		if paired {
			e.shout("hello", i == 0 || missing && i%8 == 0) // look harder now and then while someone is missing
		} else {
			e.network(len(e.localNets()), nil)
		}
		e.expire()
		time.Sleep(helloGap)
	}
}

// Refresh looks for my devices again, asking every address directly.
func (e *Engine) Refresh() { go e.shout("hello", true) }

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
		e.sendDevices()
	}
}

// Devices lists everything paired with this one, whether or not it is here right now.
func (e *Engine) Devices() []Device {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Device{}
	if e.circle == nil {
		return out
	}
	for fp, m := range e.circle.Members {
		if fp != e.fp {
			out = append(out, Device{fp, m.Name, m.OS, e.peers[fp] != nil})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		return a < b || a == b && out[i].ID < out[j].ID
	})
	return out
}

func (e *Engine) sendDevices() {
	if e.ev.Devices != nil {
		e.ev.Devices(e.Devices())
	}
}

func (e *Engine) listenUDP() {
	buf := make([]byte, 4096)
	for {
		n, from, err := e.udp.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(20 * time.Millisecond) // Windows reports unreachable hosts here
			continue
		}
		if !onLAN(from.IP, e.localNets()) {
			continue
		}
		var pb pairBeacon
		if json.Unmarshal(buf[:n], &pb) == nil && pb.App == proto {
			e.hearPair(pb, from)
			continue
		}
		e.mu.Lock()
		keys := e.circle.keys()
		e.mu.Unlock()
		for _, k := range keys {
			if plain, err := unseal(k, buf[:n]); err == nil {
				var b beacon
				if json.Unmarshal(plain, &b) == nil {
					e.hear(b, k, from)
				}
				break
			}
		}
	}
}

func (e *Engine) hear(b beacon, key string, from *net.UDPAddr) {
	if len(b.FP) != 64 || b.Port < 1 || b.Port > 65535 {
		return
	}
	// An old recording played back must not make this device answer and give itself away.
	age := time.Since(time.UnixMilli(b.Time))
	live := age < fresh && age > -fresh
	e.mu.Lock()
	c := e.circle
	if c == nil || b.FP == e.fp || c.gone(b.FP) {
		e.mu.Unlock()
		return
	}
	m, member := c.Members[b.FP]
	if !member && key != c.Key {
		e.mu.Unlock()
		return
	}
	old := e.peers[b.FP]
	if b.Type == "bye" {
		if old != nil && old.Addr == from.IP.String() {
			delete(e.peers, b.FP)
		}
		e.mu.Unlock()
		e.sendDevices()
		return
	}
	n := Member{shortName(b.Name), osLabel(b.OS)}
	if member && m != n {
		c.Members[b.FP] = n
		_ = e.saveCircle()
	}
	p := &Peer{ID: b.FP, Name: n.Name, OS: n.OS, Addr: from.IP.String(), Port: b.Port, key: key, seen: time.Now()}
	if live {
		p.udp = from.Port
	}
	if old != nil {
		p.synced = old.synced
	}
	e.peers[b.FP] = p
	changed := old == nil || member && m != n
	// If we disagree about who belongs, talk it over. One side starts, unless only one can.
	need := live && (key != c.Key || b.State != c.digest() && (e.fp < b.FP || !member)) && time.Since(p.synced) > 10*time.Second
	if need {
		p.synced = time.Now()
	}
	cp := *p
	e.mu.Unlock()
	if changed {
		e.sendDevices()
	}
	if b.Type == "hello" && live {
		if r := e.packet("here"); r != nil {
			_, _ = e.udp.WriteToUDP(r, from)
		}
	}
	if need {
		go e.syncWith(cp)
	}
}

func (e *Engine) Settings() Settings {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.set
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
	n = shortName(n)
	err := e.change(func(s *Settings) { s.Name = n })
	e.mu.Lock()
	if e.circle != nil {
		e.circle.Members[e.fp] = Member{n, osName()}
		_ = e.saveCircle()
	}
	e.mu.Unlock()
	if e.udp != nil {
		e.Refresh()
	}
	return err
}

func (e *Engine) SetFolder(f string) error { return e.change(func(s *Settings) { s.Folder = f }) }

func (e *Engine) SetMenu(on bool) error { return e.change(func(s *Settings) { s.NoMenu = !on }) }

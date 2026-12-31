// Package core is Wifihole's engine: it finds your own devices on the local network and
// moves files between them. It uses only the Go standard library and never contacts the
// internet.
package core

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	Kind   string `json:"kind"`
	Online bool   `json:"online"`
	Ask    bool   `json:"ask"` // waits for approval on this device
	By     string `json:"by"`  // the device that brought it in, if known
}

type Peer struct {
	ID, Name, OS, Addr string
	Port, udp          int
	key                string // the circle key it uses right now
	said               int64  // when it last spoke, by its own clock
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
	Kind  string `json:"kind,omitempty"`
}

type Engine struct {
	dir   string
	ev    Events
	vault Vault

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
	arrived map[string]time.Time    // finished incoming transfers, in case the sender missed it
	known   map[string]*net.UDPAddr // where each device was last heard, to find it again quickly
	byAddr  map[string]int
	pair    *pairing
	netMu   sync.Mutex
	nets    []*net.IPNet
	netAt   time.Time
	pending int
	seq     int64
	notice  string
	closed  bool
	gen     int // goes up with every Start
	phone   Phone
	unnamed bool
	kind    string // what this device is, for its picture on the others
	udp     *net.UDPConn
	tcp     net.Listener
	port    int

	// test hooks
	testLoopback   bool
	testTargets    []*net.UDPAddr
	udpPort        int
	testFree       int64
	testWrap       func(net.Conn) net.Conn
	testBeforeDone func(*tls.Conn) bool
	comeBack       time.Duration
}

func New(dir string, ev Events) (*Engine, error) { return NewSafe(dir, ev, systemVault()) }

// NewSafe is New with a place that protects the keys.
func NewSafe(dir string, ev Events, v Vault) (*Engine, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	c, err := loadIdentity(dir, v)
	if err != nil {
		return nil, err
	}
	e := &Engine{dir: dir, ev: ev, cert: c, fp: Fingerprint(c.Certificate[0]), set: loadSettings(dir), circle: loadCircle(dir, v), vault: v,
		peers: map[string]*Peer{}, live: map[string]*live{}, parked: map[string]*parked{}, refused: map[string]time.Time{},
		sent: map[string]outbox{}, arrived: map[string]time.Time{}, known: map[string]*net.UDPAddr{}, byAddr: map[string]int{}, udpPort: Port, comeBack: waitBack}
	if e.set.Name == "" {
		e.unnamed = true
		h, _ := os.Hostname() // stays between paired devices
		h = strings.TrimSuffix(strings.TrimSuffix(h, ".local"), ".lan")
		if h == "" {
			h = "My computer"
		}
		e.set.Name = shortName(h)
	}
	if e.circle != nil && !e.circle.has(e.fp) { // the identity file was lost and made again
		e.circle.Members[e.fp] = Member{e.set.Name, osName(), e.kind}
		_ = e.saveCircle()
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

// TestFlaky cuts every connection after a random number of bytes.
func (e *Engine) TestFlaky(least, most int64) {
	e.testWrap = func(c net.Conn) net.Conn {
		f := &flaky{Conn: c}
		f.left.Store(least + rand.Int64N(most-least))
		return f
	}
}

type flaky struct {
	net.Conn
	left atomic.Int64
}

func (f *flaky) use(n int, err error) (int, error) {
	if f.left.Add(-int64(n)) < 0 {
		f.Conn.Close()
	}
	return n, err
}
func (f *flaky) Read(b []byte) (int, error)  { return f.use(f.Conn.Read(b)) }
func (f *flaky) Write(b []byte) (int, error) { return f.use(f.Conn.Write(b)) }

// TestTap hands over everything that crosses the network, for the encryption tests.
func (e *Engine) TestTap(w io.Writer) {
	e.testWrap = func(c net.Conn) net.Conn { return &tap{c, w} }
}

type tap struct {
	net.Conn
	w io.Writer
}

func (t *tap) Read(b []byte) (int, error) {
	n, err := t.Conn.Read(b)
	_, _ = t.w.Write(b[:n])
	return n, err
}
func (t *tap) Write(b []byte) (int, error) { _, _ = t.w.Write(b); return t.Conn.Write(b) }

func (e *Engine) openUDP() (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: e.control}
	c, err := lc.ListenPacket(context.Background(), "udp4", ":"+strconv.Itoa(e.udpPort))
	if err != nil {
		return nil, err
	}
	return c.(*net.UDPConn), nil
}

func (e *Engine) sock() *net.UDPConn { e.mu.Lock(); defer e.mu.Unlock(); return e.udp }

// Start switches the engine on. It can be started again after Close.
func (e *Engine) Start() error {
	e.mu.Lock()
	running := e.gen > 0 && !e.closed
	e.mu.Unlock()
	if running {
		return nil
	}
	u, err := e.openUDP()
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
	e.closed = false
	e.gen++
	gen, folder := e.gen, e.set.Folder
	if filepath.Base(folder) == "Wifihole" { // our own folder: nobody else on this computer needs to look inside
		_ = os.Chmod(folder, 0o700)
	}
	e.mu.Unlock()
	go e.cleanJobs(folder)
	go e.listenUDP(u)
	go e.listenTCP(l)
	go e.beat(gen)
	return nil
}

// NetworkChanged moves to the network the phone has just joined.
func (e *Engine) NetworkChanged() {
	e.netMu.Lock()
	e.netAt = time.Time{}
	e.netMu.Unlock()
	e.mu.Lock()
	gen, off, old := e.gen, e.closed || e.gen == 0, e.udp
	e.mu.Unlock()
	if off {
		return
	}
	old.Close()
	for i := 0; i < 20; i++ {
		u, err := e.openUDP()
		if err != nil {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		e.mu.Lock()
		if e.closed || e.gen != gen {
			e.mu.Unlock()
			u.Close()
			return
		}
		e.udp = u
		e.mu.Unlock()
		go e.listenUDP(u)
		break
	}
	e.expire()
	e.shout("hello", true)
}

func (e *Engine) Close() {
	e.mu.Lock()
	if e.closed || e.gen == 0 {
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
	u, l := e.udp, e.tcp
	e.peers = map[string]*Peer{}
	e.mu.Unlock()
	e.shout("bye", false)
	u.Close()
	l.Close()
	for _, c := range conns {
		if t, ok := c.(*tls.Conn); ok {
			t.NetConn().Close() // at once: a polite goodbye can wait on a stuck connection
		} else {
			c.Close()
		}
	}
}

func osName() string {
	switch runtime.GOOS {
	case "darwin":
		return "mac"
	case "windows":
		return "windows"
	case "android":
		return "android"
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

func kindLabel(s string) string {
	switch s {
	case "laptop", "desktop", "phone", "tablet":
		return s
	}
	return ""
}

// SetKind says what this device is. Call it before Start.
func (e *Engine) SetKind(k string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.kind = kindLabel(k)
	if e.circle != nil && e.circle.has(e.fp) {
		m := e.circle.Members[e.fp]
		m.Kind = e.kind
		e.circle.Members[e.fp] = m
	}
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
	b, _ := json.Marshal(beacon{kind, e.fp, e.set.Name, osName(), e.port, time.Now().UnixMilli(), e.circle.digest(), e.kind})
	key := e.circle.Key
	e.mu.Unlock()
	return seal(key, b)
}

// spread sends one packet to the whole network: by broadcast, and with wide also to each
// address in turn, for routers that drop broadcasts.
func (e *Engine) spread(b []byte, wide bool) (nets int, fail error) {
	l := e.localNets()
	u := e.sock()
	if u == nil {
		return len(l), nil
	}
	sent := false
	for _, n := range l {
		if n.IP.IsLoopback() {
			continue
		}
		if _, err := u.WriteToUDP(b, &net.UDPAddr{IP: broadcastOf(n), Port: Port}); err != nil {
			fail = err
		} else {
			sent = true
		}
		if !wide {
			continue
		}
		for i, ip := range sweep(n) {
			_, _ = u.WriteToUDP(b, &net.UDPAddr{IP: ip, Port: Port})
			if i%32 == 31 {
				time.Sleep(5 * time.Millisecond)
			}
		}
	}
	e.mu.Lock()
	t := e.testTargets
	e.mu.Unlock()
	for _, a := range t {
		_, _ = u.WriteToUDP(b, a)
		sent = true
	}
	if sent {
		fail = nil
	}
	return len(l), fail
}

func (e *Engine) shout(kind string, wide bool) {
	b := e.packet(kind)
	u := e.sock()
	if b == nil || u == nil {
		return // nothing paired yet: stay silent
	}
	nets := e.localNets()
	// Devices found by the wide search may never hear a broadcast, so keep talking to them directly.
	e.mu.Lock()
	var direct []*net.UDPAddr
	for _, a := range e.known {
		if onLAN(a.IP, nets) {
			direct = append(direct, a)
		}
	}
	e.mu.Unlock()
	for _, a := range direct {
		_, _ = u.WriteToUDP(b, a)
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

func (e *Engine) beat(gen int) {
	for i := 0; ; i++ {
		e.mu.Lock()
		closed, paired, missing := e.closed || e.gen != gen, e.circle != nil, false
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
			by, ask := e.circle.Unsure[fp]
			out = append(out, Device{fp, m.Name, m.OS, m.Kind, e.peers[fp] != nil, ask, e.circle.Members[by].Name})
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

func (e *Engine) listenUDP(u *net.UDPConn) {
	buf := make([]byte, 4096)
	for {
		n, from, err := u.ReadFromUDP(buf)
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
	if !member && b.Type == "bye" {
		e.mu.Unlock()
		return
	}
	old := e.peers[b.FP]
	if old != nil && (b.Time < old.said || !live && old.Addr != from.IP.String()) { // a copy of something it said before
		e.mu.Unlock()
		return
	}
	if b.Type == "bye" {
		if old != nil && old.Addr == from.IP.String() {
			delete(e.peers, b.FP)
		}
		e.mu.Unlock()
		e.sendDevices()
		return
	}
	n := Member{shortName(b.Name), osLabel(b.OS), kindLabel(b.Kind)}
	if member && m != n {
		c.Members[b.FP] = n
		_ = e.saveCircle()
	}
	p := &Peer{ID: b.FP, Name: n.Name, OS: n.OS, Addr: from.IP.String(), Port: b.Port, key: key, said: b.Time, seen: time.Now()}
	if live {
		p.udp = from.Port
		e.known[b.FP] = from
	}
	if old != nil {
		p.synced = old.synced
	}
	e.peers[b.FP] = p
	if !member { // it has the key, but only the person can say whether it belongs here
		c.ask(b.FP, n, "")
		_ = e.saveCircle()
	}
	sure := c.sure(b.FP)
	changed := old == nil || member && m != n
	// If we disagree about who belongs, talk it over. One side starts, unless only one can.
	need := sure && live && (key != c.Key || b.State != c.digest() && e.fp < b.FP) && time.Since(p.synced) > 10*time.Second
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
			_, _ = e.sock().WriteToUDP(r, from)
		}
	}
	if need {
		go e.syncWith(cp)
	}
}

// Busy says whether anything is moving or waiting to continue.
func (e *Engine) Busy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.live) > 0 || len(e.parked) > 0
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
		e.circle.Members[e.fp] = Member{n, osName(), e.kind}
		_ = e.saveCircle()
	}
	e.mu.Unlock()
	e.Refresh()
	return err
}

// DefaultName is used until the user chooses a name.
func (e *Engine) DefaultName(n string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.unnamed && n != "" {
		e.set.Name = shortName(n)
	}
}

func (e *Engine) SetFolder(f string) error { return e.change(func(s *Settings) { s.Folder = f }) }

// SetLook changes the language ("" follows the system), the sound, and whether the hint still shows.
func (e *Engine) SetLook(lang string, quiet, learned bool) error {
	return e.change(func(s *Settings) { s.Lang, s.Quiet, s.Learned = lang, quiet, learned })
}

func (e *Engine) SetMenu(on bool) error { return e.change(func(s *Settings) { s.NoMenu = !on }) }

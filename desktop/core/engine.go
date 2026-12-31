// Package core is Wifihole's engine: it finds your own devices on the local network and
// moves files between them. It uses only the Go standard library and never contacts the
// internet.
package core

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	Port      = 47810 // only while pairing
	proto     = 3
	chunk     = 256 << 10
	maxFiles  = 20000
	maxFrame  = 8 << 20
	peerTTL   = 85 * time.Second
	slowGap   = 30 * time.Second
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
	By     string `json:"by"`  // the device that brought it in or removed it
	Out    bool   `json:"out"` // it was removed on that device, and waits for an answer here
}

type Peer struct {
	ID, Name, OS, Addr string
	Port               int
	said               int64 // when it last spoke, by its own clock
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

type Engine struct {
	dir   string
	ev    Events
	vault Vault

	mu      sync.Mutex
	cert    tls.Certificate
	fp      string
	set     Settings
	book    Book
	keys    map[string]string // worked out for each pair, only in memory
	heard   map[string]string // the last news from each device
	ears    map[int]ear
	peers   map[string]*Peer
	live    map[string]*live
	inbox   map[string]*live // incoming ones whose files are still open, also just after a cancel
	again   map[string]bool  // Retry is looking for the files
	parked  map[string]*parked
	refused map[string]time.Time // transfers I cancelled, by key
	sent    map[string]outbox
	arrived map[string]time.Time    // finished incoming transfers, in case the sender missed it
	known   map[string]*net.UDPAddr // where each device was last heard, to find it again quickly
	byAddr  map[string]int
	pair    *pairing
	tuneMu  sync.Mutex
	showMu  sync.Mutex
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
	kind    string       // what this device is, for its picture on the others
	udp     *net.UDPConn // only for sending
	ctx     context.Context
	wake    chan bool
	quick   time.Time // speak more often until then
	slowGap time.Duration
	ttl     time.Duration
	renewed bool
	tcp     net.Listener
	port    int

	// test hooks
	testLoopback   bool
	testTargets    []*net.UDPAddr
	testNoCast     bool
	testPost       func([]byte, *net.UDPAddr)
	udpPort        int
	testFree       int64
	testWrap       func(net.Conn) net.Conn
	testBeforeDone func(*tls.Conn) bool
	comeBack       time.Duration
}

func New(dir string, ev Events) (*Engine, error) { return NewSafe(dir, ev, systemVault(dir)) }

// NewSafe is New with a place that protects the keys.
func NewSafe(dir string, ev Events, v Vault) (*Engine, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	renewed := dropOld(dir)
	_, had := os.Stat(filepath.Join(dir, identityFile))
	c, err := loadIdentity(dir, v)
	if err != nil {
		return nil, err
	}
	e := &Engine{dir: dir, ev: ev, vault: v, cert: c, fp: Fingerprint(c.Certificate[0]), set: loadSettings(dir), renewed: renewed,
		keys: map[string]string{}, heard: map[string]string{}, ears: map[int]ear{}, ctx: context.Background(), wake: make(chan bool, 1), slowGap: slowGap, ttl: peerTTL,
		peers: map[string]*Peer{}, live: map[string]*live{}, inbox: map[string]*live{}, again: map[string]bool{}, parked: map[string]*parked{}, refused: map[string]time.Time{},
		sent: map[string]outbox{}, arrived: map[string]time.Time{}, known: map[string]*net.UDPAddr{}, byAddr: map[string]int{}, udpPort: Port, comeBack: waitBack}
	e.book = e.loadBook()
	if had != nil && len(e.book.Friends) > 0 { // a new private key means that nobody knows this device any more
		e.book = Book{Friends: map[string]Friend{}}
		_ = e.saveBook()
	}
	if e.set.Name == "" {
		e.unnamed = true
		h, _ := os.Hostname() // stays between paired devices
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

func (e *Engine) sock() *net.UDPConn { e.mu.Lock(); defer e.mu.Unlock(); return e.udp }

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

func (e *Engine) sendDevices() {
	if e.ev.Devices != nil {
		e.showMu.Lock()
		defer e.showMu.Unlock()
		e.ev.Devices(e.Devices())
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

// Start switches the engine on. It can be started again after Close.
func (e *Engine) Start() error {
	e.mu.Lock()
	running := e.gen > 0 && !e.closed
	e.mu.Unlock()
	if running {
		return nil
	}
	u, err := e.listen(0)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp4", ":0") // a different port every time
	if err != nil {
		u.Close()
		return err
	}
	e.mu.Lock()
	e.udp, e.tcp, e.port = u, l, l.Addr().(*net.TCPAddr).Port
	e.closed = false
	e.quick = time.Now().Add(quickTime)
	e.gen++
	gen, folder := e.gen, e.set.Folder
	if filepath.Base(folder) == "Wifihole" { // our own folder: nobody else on this computer needs to look inside
		_ = os.Chmod(folder, 0o700)
	}
	e.mu.Unlock()
	go e.cleanJobs(folder)
	go e.listenTCP(l)
	e.tune()
	go e.beat(gen)
	return nil
}

// NetworkChanged moves to the network the device has just joined.
func (e *Engine) NetworkChanged() {
	e.netMu.Lock()
	e.netAt = time.Time{}
	e.netMu.Unlock()
	e.mu.Lock()
	gen, off, old := e.gen, e.closed || e.gen == 0, e.udp
	ears := e.ears
	if !off {
		e.ears = map[int]ear{}
	}
	e.mu.Unlock()
	if off {
		return
	}
	for _, x := range ears {
		x.Close()
	}
	if u, err := e.listen(0); err == nil {
		e.mu.Lock()
		if e.closed || e.gen != gen || e.udp != old {
			e.mu.Unlock()
			u.Close()
			return
		}
		e.udp = u
		e.mu.Unlock()
		old.Close()
	}
	e.pairRetune()
	e.tune()
	e.expire()
	e.hurry(quickTime)
	e.shout("hello", true)
}

func (e *Engine) Close() {
	e.mu.Lock()
	if e.closed || e.gen == 0 {
		e.mu.Unlock()
		return
	}
	e.closed = true
	var conns []net.Conn
	for _, l := range e.live {
		if l.conn != nil {
			conns = append(conns, l.conn)
		}
	}
	u, l, ears := e.udp, e.tcp, e.ears
	e.ears = map[int]ear{}
	e.peers = map[string]*Peer{}
	e.mu.Unlock()
	select {
	case e.wake <- true:
	default:
	}
	l.Close()
	for _, c := range conns {
		hangUp(c)
	}
	e.PairStop()
	e.shout("bye", false)
	u.Close()
	for _, x := range ears {
		x.Close()
	}
}

// Renewed says whether an older version was paired here. Its shared key is gone, so the
// devices have to be paired once more.
func (e *Engine) Renewed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.renewed && len(e.book.Friends) == 0
}

// Devices lists everything this device knows, whether or not it is here right now.
func (e *Engine) Devices() []Device {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Device{}
	for id, f := range e.book.Friends {
		by := f.By
		if f.Out != "" {
			by = f.Out
		}
		out = append(out, Device{id, f.Name, f.OS, f.Kind, e.peers[id] != nil, !f.sure(), e.book.Friends[by].Name, f.Out != ""})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		return a < b || a == b && out[i].ID < out[j].ID
	})
	return out
}

func (e *Engine) SetLock(on bool) error { return e.change(func(s *Settings) { s.Lock = on }) }

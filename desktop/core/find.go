package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net"
	"runtime"
	"strconv"
	"syscall"
	"time"
)

// How my devices find each other. Each pair has its own packets, encrypted with its own key and
// sent to a port that only the two can work out and that changes every day. A device speaks up
// when it arrives, when it is opened and when it looks for somebody, and is quiet otherwise.

const (
	quickTime = 30 * time.Second
	quickGap  = 4 * time.Second
)

// beacon says "I am here" to one device. Who is speaking follows from the key.
type beacon struct {
	Type  string `json:"t"` // hello, here, bye
	Name  string `json:"name"`
	OS    string `json:"os"`
	Kind  string `json:"kind,omitempty"`
	Port  int    `json:"port"` // for connections
	Ear   int    `json:"ear"`  // where this device listens for the other one
	Time  int64  `json:"time"`
	State string `json:"state"`
}

// ear is a port on which one particular device may speak to me.
type ear struct {
	*net.UDPConn
	id   string
	port int
	day  int64
}

func today() int64 { return time.Now().Unix() / 86400 }

// earPort is where the device `to` listens for the other one of the pair on a day.
func earPort(key, to string, day int64) int {
	return 20000 + int(binary.BigEndian.Uint16(derive(key, "port", to, strconv.FormatInt(day, 10))))%25000 // always below the pairing port
}

// seal hides an announcement. The length is random too, so nothing about it stays the same.
func seal(key, from string, plain []byte) []byte {
	for n := 400 + rand.IntN(500); len(plain) < n; {
		plain = append(plain, ' ')
	}
	b, _ := aes.NewCipher(derive(key, "beacon", from))
	g, _ := cipher.NewGCM(b)
	n := random(12)
	return g.Seal(n, n, plain, nil)
}

func unseal(key, from string, p []byte) ([]byte, error) {
	if len(p) < 28 {
		return nil, errors.New("short")
	}
	b, err := aes.NewCipher(derive(key, "beacon", from))
	if err != nil {
		return nil, err
	}
	g, _ := cipher.NewGCM(b)
	return g.Open(nil, p[:12], p[12:], nil)
}

func (e *Engine) listen(port int) (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: e.control}
	c, err := lc.ListenPacket(e.ctx, "udp4", ":"+strconv.Itoa(port))
	if err != nil {
		return nil, err
	}
	return c.(*net.UDPConn), nil
}

// tune opens the ears that are needed today and closes the rest.
func (e *Engine) tune() {
	e.tuneMu.Lock()
	defer e.tuneMu.Unlock()
	e.mu.Lock()
	off := e.closed || e.gen == 0
	want := map[int]ear{}
	if !off {
		d := today()
		for id := range e.book.Friends {
			if k := e.pairKey(id); k != "" {
				for i := int64(-1); i <= 1; i++ { // clocks differ, and midnight comes for everybody
					want[earPort(k, e.fp, d+i)] = ear{id: id, day: d + i}
				}
			}
		}
	}
	var shut []*net.UDPConn
	for port, x := range e.ears {
		if w, ok := want[port]; !ok || w.id != x.id {
			shut = append(shut, x.UDPConn)
			delete(e.ears, port)
		}
	}
	for port := range e.ears {
		delete(want, port)
	}
	e.mu.Unlock()
	for _, c := range shut {
		c.Close()
	}
	for port, w := range want {
		u, err := e.listen(port)
		if err != nil {
			continue // another app has it; there are two more, and this device still speaks up itself
		}
		w.UDPConn, w.port = u, port
		e.mu.Lock()
		if e.closed {
			e.mu.Unlock()
			u.Close()
			return
		}
		e.ears[port] = w
		e.mu.Unlock()
		go e.hearAll(w)
	}
}

// myEar is the port to announce to one device. e.mu must be held.
func (e *Engine) myEar(id string) int {
	best, d := 0, today()
	for p, x := range e.ears {
		if x.id == id && (best == 0 || x.day == d) {
			best = p
		}
	}
	return best
}

func (e *Engine) hearAll(x ear) {
	buf := make([]byte, 4096)
	for {
		n, from, err := x.ReadFromUDP(buf)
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
		e.mu.Lock()
		k := e.pairKey(x.id)
		e.mu.Unlock()
		if k == "" {
			return
		}
		var b beacon
		if plain, err := unseal(k, x.id, buf[:n]); err == nil && json.Unmarshal(plain, &b) == nil {
			e.hear(b, x.id, from.IP)
		}
	}
}

func (e *Engine) hear(b beacon, id string, from net.IP) {
	if b.Port < 1 || b.Port > 65535 || b.Ear < 0 || b.Ear > 65535 {
		return
	}
	// An old recording played back must not make this device answer and give itself away.
	age := time.Since(time.UnixMilli(b.Time))
	live := age < fresh && age > -fresh
	e.mu.Lock()
	f, ok := e.book.Friends[id]
	if !ok || e.closed {
		e.mu.Unlock()
		return
	}
	old := e.peers[id]
	if old != nil && (b.Time < old.said || !live && old.Addr != from.String()) { // a copy of something it said before
		e.mu.Unlock()
		return
	}
	if b.Type == "bye" {
		if old != nil && old.Addr == from.String() {
			delete(e.peers, id)
		}
		e.mu.Unlock()
		e.sendDevices()
		return
	}
	n := f
	n.Name, n.OS, n.Kind = shortName(b.Name), osLabel(b.OS), kindLabel(b.Kind)
	renamed := n.Name != f.Name || n.OS != f.OS || n.Kind != f.Kind
	if renamed {
		e.book.Friends[id] = n
		_ = e.saveBook()
	}
	p := &Peer{ID: id, Name: n.Name, OS: n.OS, Addr: from.String(), Port: b.Port, said: b.Time, seen: time.Now()}
	if live && b.Ear > 0 {
		e.known[id] = &net.UDPAddr{IP: from, Port: b.Ear}
	}
	if old != nil {
		p.synced = old.synced
	}
	e.peers[id] = p
	need := live && f.sure() && b.State != e.heard[id] && time.Since(p.synced) > 5*time.Second
	if need {
		p.synced = time.Now()
	}
	cp := *p
	e.mu.Unlock()
	if old == nil || renamed {
		e.sendDevices()
	}
	if b.Type == "hello" && live && f.sure() {
		e.whisper(id, "here")
	}
	if need {
		go e.syncWith(cp)
	}
}

// whisper answers one device directly.
func (e *Engine) whisper(id, kind string) {
	e.mu.Lock()
	b, to, u := e.packet(id, kind), e.known[id], e.udp
	e.mu.Unlock()
	if b != nil && to != nil && u != nil {
		e.post(u, b, to)
	}
}

func (e *Engine) post(u *net.UDPConn, b []byte, to *net.UDPAddr) error {
	if e.testPost != nil {
		e.testPost(b, to)
	}
	_, err := u.WriteToUDP(b, to)
	return err
}

// packet is called with e.mu held.
func (e *Engine) packet(id, kind string) []byte {
	k := e.pairKey(id)
	if k == "" {
		return nil
	}
	b, _ := json.Marshal(beacon{kind, e.set.Name, osName(), e.kind, e.port, e.myEar(id), time.Now().UnixMilli(), e.book.news().digest()})
	return seal(k, e.fp, b)
}

// shout speaks to each of my devices: directly where it was last, and to the whole network
// only while it is missing. With wide, every address is asked in turn, for routers that drop
// broadcasts.
func (e *Engine) shout(kind string, wide bool) {
	nets := e.localNets()
	type letter struct {
		b       []byte
		known   *net.UDPAddr
		missing bool
		port    int
	}
	var l []letter
	e.mu.Lock()
	u := e.udp
	for id := range e.book.Friends {
		b := e.packet(id, kind)
		if b == nil {
			continue
		}
		x := letter{b: b, missing: e.peers[id] == nil, port: earPort(e.pairKey(id), id, today())}
		if a := e.known[id]; a != nil && onLAN(a.IP, nets) {
			x.known = a
		}
		l = append(l, x)
	}
	loop := e.testLoopback && !e.testNoCast
	e.mu.Unlock()
	if u == nil {
		return
	}
	rand.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
	var fail error
	sent := false
	try := func(b []byte, ip net.IP, port int) {
		if err := e.post(u, b, &net.UDPAddr{IP: ip, Port: port}); err != nil {
			fail = err
		} else {
			sent = true
		}
	}
	for _, x := range l {
		if x.known != nil {
			try(x.b, x.known.IP, x.known.Port)
		}
		if !x.missing && x.known != nil || kind == "bye" {
			continue
		}
		if loop {
			try(x.b, net.IPv4(127, 0, 0, 1), x.port)
		}
		for _, n := range nets {
			if n.IP.IsLoopback() {
				continue
			}
			try(x.b, broadcastOf(n), x.port)
			if !wide {
				continue
			}
			for i, ip := range sweep(n) {
				_ = e.post(u, x.b, &net.UDPAddr{IP: ip, Port: x.port})
				if i%32 == 31 {
					time.Sleep(5 * time.Millisecond)
				}
			}
		}
	}
	if sent {
		fail = nil
	}
	e.network(len(nets), fail)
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

// hurry makes this device speak more often for a while, because somebody is waiting.
func (e *Engine) hurry(d time.Duration) {
	e.mu.Lock()
	idle := time.Now().After(e.quick)
	if t := time.Now().Add(d); t.After(e.quick) {
		e.quick = t
	}
	e.mu.Unlock()
	if idle {
		select {
		case e.wake <- true:
		default:
		}
	}
}

func (e *Engine) beat(gen int) {
	cleaned := time.Now()
	for i := 0; ; i++ {
		e.mu.Lock()
		closed, missing := e.closed || e.gen != gen, len(e.peers) < len(e.book.Friends)
		friends := len(e.book.Friends)
		gap := e.slowGap
		if time.Now().Before(e.quick) {
			gap = min(quickGap, e.slowGap)
		}
		e.mu.Unlock()
		if closed {
			return
		}
		e.tune()
		if friends > 0 {
			e.shout("hello", i == 0 || missing && i%8 == 0) // look harder now and then while someone is missing
		} else {
			e.network(len(e.localNets()), nil)
		}
		e.expire()
		if time.Since(cleaned) > time.Hour && !e.Busy() { // unfinished files go after a day, also if the app is never closed
			cleaned = time.Now()
			e.cleanJobs(e.Settings().Folder)
		}
		select {
		case <-time.After(gap + rand.N(gap/6+1)): // never quite the same, so there is no rhythm to spot
		case <-e.wake:
		}
	}
}

// Refresh looks for my devices again, asking every address directly.
func (e *Engine) Refresh() {
	e.hurry(quickTime)
	go e.shout("hello", true)
}

// doubt checks on a device that didn't answer when it should have.
func (e *Engine) doubt(id string) {
	at := time.Now()
	e.whisper(id, "hello")
	time.Sleep(2500 * time.Millisecond)
	e.mu.Lock()
	p := e.peers[id]
	gone := p != nil && p.seen.Before(at)
	if gone {
		delete(e.peers, id)
	}
	e.mu.Unlock()
	if gone {
		e.sendDevices()
	}
}

func (e *Engine) expire() {
	nets := e.localNets()
	e.mu.Lock()
	changed := false
	for id, p := range e.peers {
		if time.Since(p.seen) > e.ttl || !onLAN(net.ParseIP(p.Addr), nets) {
			delete(e.peers, id)
			changed = true
		}
	}
	e.mu.Unlock()
	if changed {
		e.sendDevices()
	}
}

// whoKnocks finds the device whose key made an answer.
func (e *Engine) whoKnocks(q, a []byte) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for id := range e.book.Friends {
		if k := e.pairKey(id); k != "" && hmac.Equal(derive(k, "gate", id, hex.EncodeToString(q)), a) {
			return id
		}
	}
	return ""
}

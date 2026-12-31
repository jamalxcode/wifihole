package core

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"sync"
	"time"
)

// PairState is what the pairing screen shows.
type PairState struct {
	Stage string   `json:"stage"` // off, looking, code, waiting, done, error
	Found []Device `json:"found"`
	Peer  string   `json:"peer"`
	Code  string   `json:"code"`
	Error string   `json:"error"`
}

// pairBeacon is the only thing Wifihole ever says in the open, and only while the
// pairing screen is showing. The id is new each time.
type pairBeacon struct {
	App  int    `json:"wifihole"`
	Type string `json:"pair"` // look, here
	ID   string `json:"id"`
	Name string `json:"name"`
	OS   string `json:"os"`
	Port int    `json:"port"`
}

const pairLimit = 5 * time.Minute

type pairing struct {
	id    string
	found map[string]*pairPeer
	sess  *pairSess
	state PairState
	udp   *net.UDPConn
	tcp   net.Listener
}

type pairPeer struct {
	pairBeacon
	addr string
	udp  int
	seen time.Time
}

type pairSess struct {
	peer   string // the other side's id
	mine   bool   // started here
	coded  bool
	conn   net.Conn
	answer chan bool
}

func (e *Engine) PairStart() {
	p := &pairing{id: hex.EncodeToString(random(8)), found: map[string]*pairPeer{}}
	p.state = PairState{Stage: "looking", Found: []Device{}}
	e.pairDrop()
	// The only fixed port, and open only while the pairing screen is.
	u, err := e.listen(e.udpPort)
	if err == nil {
		if p.tcp, err = net.Listen("tcp4", ":0"); err != nil {
			u.Close()
		} else {
			p.udp = u
		}
	}
	e.mu.Lock()
	e.pair = p
	e.mu.Unlock()
	if err != nil {
		e.pairShow(p, func(x *PairState) {
			x.Stage, x.Error = "error", "Another app is using the network port for pairing. Close it and try again."
		})
		return
	}
	go e.pairListen(p, u)
	go e.pairAccept(p)
	e.pairShow(p, nil)
	go func() {
		end := time.Now().Add(pairLimit)
		for i := 0; ; i++ {
			e.mu.Lock()
			on := e.pair == p && !e.closed
			drop := false
			for id, f := range p.found {
				if time.Since(f.seen) > 9*time.Second {
					delete(p.found, id)
					drop = true
				}
			}
			var direct []*net.UDPAddr // they may never hear a broadcast
			for _, f := range p.found {
				direct = append(direct, &net.UDPAddr{IP: net.ParseIP(f.addr), Port: f.udp})
			}
			busy := p.sess != nil
			e.mu.Unlock()
			if !on {
				return
			}
			if time.Now().After(end) && !busy {
				e.PairStop()
				return
			}
			if drop {
				e.pairShow(p, nil)
			}
			look := e.pairPacket(p, "look")
			for _, a := range direct {
				e.pairPost(p, look, a)
			}
			e.pairSpread(p, look, i%5 == 0)
			time.Sleep(2 * time.Second)
		}
	}()
}

func (e *Engine) PairStop() {
	e.showMu.Lock()
	defer e.showMu.Unlock()
	if e.pairDrop() && e.ev.Pair != nil {
		e.ev.Pair(PairState{Stage: "off", Found: []Device{}})
	}
}

// pairDrop ends pairing without a word.
func (e *Engine) pairDrop() bool {
	e.mu.Lock()
	p := e.pair
	e.pair = nil
	var c net.Conn
	if p != nil && p.sess != nil {
		c = p.sess.conn
	}
	p.shut()
	e.mu.Unlock()
	if c != nil {
		c.Close()
	}
	return p != nil
}

// shut closes the door again. e.mu must be held.
func (p *pairing) shut() {
	if p != nil && p.udp != nil {
		p.udp.Close()
	}
	if p != nil && p.tcp != nil {
		p.tcp.Close()
	}
}

func (e *Engine) pairPost(p *pairing, b []byte, to *net.UDPAddr) {
	e.mu.Lock()
	u := p.udp
	e.mu.Unlock()
	if u != nil {
		_ = e.post(u, b, to)
	}
}

func (e *Engine) pairSpread(p *pairing, b []byte, wide bool) {
	for _, n := range e.localNets() {
		if n.IP.IsLoopback() {
			continue
		}
		e.pairPost(p, b, &net.UDPAddr{IP: broadcastOf(n), Port: Port})
		if wide {
			for i, ip := range sweep(n) {
				e.pairPost(p, b, &net.UDPAddr{IP: ip, Port: Port})
				if i%32 == 31 {
					time.Sleep(5 * time.Millisecond)
				}
			}
		}
	}
	e.mu.Lock()
	t := e.testTargets
	e.mu.Unlock()
	for _, a := range t {
		e.pairPost(p, b, a)
	}
}

func (e *Engine) pairListen(p *pairing, u *net.UDPConn) {
	buf := make([]byte, 2048)
	for {
		n, from, err := u.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(20 * time.Millisecond)
			continue
		}
		var b pairBeacon
		if onLAN(from.IP, e.localNets()) && json.Unmarshal(buf[:n], &b) == nil && b.App == proto {
			e.hearPair(b, from)
		}
	}
}

func (e *Engine) pairAccept(p *pairing) {
	slots := make(chan bool, 4)
	for {
		c, err := p.tcp.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if !onLAN(c.RemoteAddr().(*net.TCPAddr).IP, e.localNets()) {
			c.Close()
			continue
		}
		select {
		case slots <- true:
			go func() {
				raw := e.wrap(c)
				_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
				e.pairServe(p, raw, func() { <-slots })
				raw.Close()
			}()
		default:
			c.Close()
		}
	}
}

// pairRetune keeps the pairing screen working when the device changes networks.
func (e *Engine) pairRetune() {
	e.mu.Lock()
	p := e.pair
	var old *net.UDPConn
	if p != nil {
		old, p.udp = p.udp, nil
	}
	e.mu.Unlock()
	if old == nil {
		return
	}
	old.Close()
	for i := 0; i < 10; i++ {
		if u, err := e.listen(e.udpPort); err == nil {
			e.mu.Lock()
			if e.pair != p {
				e.mu.Unlock()
				u.Close()
				return
			}
			p.udp = u
			e.mu.Unlock()
			go e.pairListen(p, u)
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func (e *Engine) pairPacket(p *pairing, kind string) []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	// Everyone on the Wi-Fi can read this, so it says only what kind of device it is. The
	// name follows over the encrypted connection.
	b, _ := json.Marshal(pairBeacon{proto, kind, p.id, kindName(osName()), osName(), p.tcp.Addr().(*net.TCPAddr).Port})
	return b
}

func kindName(os string) string {
	switch os {
	case "mac":
		return "Mac"
	case "windows":
		return "Windows PC"
	case "android":
		return "Android device"
	}
	return "Computer"
}

func (e *Engine) pairShow(p *pairing, f func(*PairState)) {
	e.showMu.Lock() // one at a time, or an older picture could arrive last and stay
	defer e.showMu.Unlock()
	e.mu.Lock()
	if e.pair != p {
		e.mu.Unlock()
		return
	}
	if f != nil {
		f(&p.state)
	}
	p.state.Found = []Device{}
	for id, x := range p.found {
		p.state.Found = append(p.state.Found, Device{ID: id, Name: x.Name, OS: x.OS, Online: true})
	}
	sort.Slice(p.state.Found, func(i, j int) bool { return p.state.Found[i].Name < p.state.Found[j].Name })
	s := p.state
	e.mu.Unlock()
	if e.ev.Pair != nil {
		e.ev.Pair(s)
	}
}

func (e *Engine) hearPair(b pairBeacon, from *net.UDPAddr) {
	e.mu.Lock()
	p := e.pair
	if p == nil || b.ID == p.id || len(b.ID) != 16 || b.Port < 1 || b.Port > 65535 || len(p.found) > 30 {
		e.mu.Unlock()
		return
	}
	b.Name, b.OS = shortName(b.Name), osLabel(b.OS)
	isNew := p.found[b.ID] == nil
	p.found[b.ID] = &pairPeer{b, from.IP.String(), from.Port, time.Now()}
	e.mu.Unlock()
	if isNew {
		e.pairShow(p, nil)
	}
	if b.Type == "look" {
		e.pairPost(p, e.pairPacket(p, "here"), from)
	}
}

// PairPick starts pairing with one of the devices found.
func (e *Engine) PairPick(id string) {
	e.mu.Lock()
	p := e.pair
	if p == nil || p.sess != nil || p.found[id] == nil {
		e.mu.Unlock()
		return
	}
	to := *p.found[id]
	s := &pairSess{peer: id, mine: true, answer: make(chan bool, 1)}
	p.sess = s
	e.mu.Unlock()
	go func() {
		raw, err := e.dial(to.addr, to.Port)
		if err != nil { // it may have only just joined the Wi-Fi
			time.Sleep(time.Second)
			raw, err = e.dial(to.addr, to.Port)
		}
		if err != nil {
			e.pairEnd(p, s, errors.New("couldn't reach "+to.Name))
			return
		}
		defer raw.Close()
		_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
		e.mu.Lock()
		off := e.pair != p || p.sess != s // cancelled while it was connecting
		s.conn = raw
		e.mu.Unlock()
		if off {
			return
		}
		cert, _, _ := e.me()
		c := tls.Client(raw, tlsConfig(cert))
		e.pairEnd(p, s, e.pairTalk(p, s, c, true, message{}))
	}()
}

// PairConfirm is the person's answer to "is this the same number?".
func (e *Engine) PairConfirm(yes bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.pair != nil && e.pair.sess != nil && e.pair.sess.coded {
		select {
		case e.pair.sess.answer <- yes:
		default:
		}
	}
}

func (e *Engine) pairServe(p *pairing, raw net.Conn, seated func()) {
	free := sync.OnceFunc(seated)
	defer free()
	cert, _, _ := e.me()
	c := tls.Server(raw, tlsConfig(cert))
	if c.Handshake() != nil {
		return
	}
	m, err := readMsg(c, 4096)
	if err != nil {
		return
	}
	s := &pairSess{peer: m.ID, conn: raw, answer: make(chan bool, 1)}
	e.mu.Lock()
	old := p.sess
	// Both people may tap at the same moment. Then the lower id gives way.
	yield := old != nil && old.mine && !old.coded && old.peer == m.ID && p.id < m.ID
	ok := e.pair == p && (old == nil || yield)
	if ok {
		p.sess = s
	}
	e.mu.Unlock()
	if !ok {
		_ = writeMsg(c, message{Reason: "busy"})
		return
	}
	if old != nil && old.conn != nil {
		old.conn.Close()
	}
	free() // the rest takes as long as the person needs
	e.pairEnd(p, s, e.pairTalk(p, s, c, false, m))
}

func (e *Engine) pairEnd(p *pairing, s *pairSess, err error) {
	e.mu.Lock()
	mine := e.pair == p && p.sess == s
	if mine {
		p.sess = nil
	}
	e.mu.Unlock()
	if !mine {
		return
	}
	if err != nil {
		e.pairShow(p, func(x *PairState) { x.Stage, x.Error, x.Code = "error", sentence(err), "" })
		return
	}
	e.pairShow(p, func(x *PairState) { x.Stage, x.Code = "done", "" })
	e.mu.Lock()
	if e.pair == p {
		e.pair = nil
		p.shut()
	}
	e.mu.Unlock()
	e.tune()
	e.sendDevices()
	e.Refresh()
	e.tell()
}

// pairCode is the number both screens show. The side that connects commits to its random
// value before seeing the other's, so a device in the middle gets one blind guess in a million.
func pairCode(client, server string, nc, ns []byte) string {
	h := sha256.New()
	h.Write([]byte("wifihole-pair-3|" + client + "|" + server + "|"))
	h.Write(nc)
	h.Write(ns)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(h.Sum(nil))%1000000)
}

func (e *Engine) pairTalk(p *pairing, s *pairSess, c *tls.Conn, client bool, first message) error {
	gone := errors.New("the other device stopped pairing. Start again on both")
	_, me, name := e.me()
	nonce := random(32)
	var them, nm message
	var err error
	if client {
		if c.Handshake() != nil {
			return gone
		}
		sum := sha256.Sum256(nonce)
		if writeMsg(c, message{V: proto, ID: p.id, Name: name, OS: osName(), Commit: hex.EncodeToString(sum[:])}) != nil {
			return gone
		}
		if them, err = readMsg(c, 4096); err != nil {
			return gone
		}
		if them.Reason == "busy" {
			return errors.New("the other device is busy pairing. Try again")
		}
		nm = them
		if writeMsg(c, message{Nonce: hex.EncodeToString(nonce)}) != nil {
			return gone
		}
	} else {
		them = first
		if writeMsg(c, message{V: proto, Name: name, OS: osName(), Nonce: hex.EncodeToString(nonce)}) != nil {
			return gone
		}
		if nm, err = readMsg(c, 4096); err != nil {
			return gone
		}
	}
	theirs, err := hex.DecodeString(nm.Nonce)
	if err != nil || len(theirs) != 32 {
		return gone
	}
	if !client {
		if sum := sha256.Sum256(theirs); hex.EncodeToString(sum[:]) != them.Commit {
			return errors.New("something on this network interfered. Pair on a Wi-Fi you trust")
		}
	}
	if them.V != proto {
		return errors.New("the other device has a different version of Wifihole. Update both")
	}
	fp, err := peerFingerprint(c)
	if err != nil {
		return gone
	}
	other := Friend{Name: shortName(them.Name), OS: osLabel(them.OS), Cert: c.ConnectionState().PeerCertificates[0].Raw}
	if _, err := publicKey(other.Cert); err != nil || fp == me {
		return gone
	}
	code := ""
	if client {
		code = pairCode(me, fp, nonce, theirs)
	} else {
		code = pairCode(fp, me, theirs, nonce)
	}
	e.mu.Lock()
	s.coded = true
	e.mu.Unlock()
	e.pairShow(p, func(x *PairState) { x.Stage, x.Peer, x.Code, x.Error = "code", other.Name, code, "" })

	_ = c.SetDeadline(time.Now().Add(2 * time.Minute))
	heard := make(chan message, 3)
	go func() {
		for i := 0; i < 3; i++ {
			m, err := readMsg(c, maxFrame)
			if err != nil {
				close(heard)
				return
			}
			heard <- m
			if m.Reason != "" || m.Done {
				return
			}
		}
	}()
	mineOK, theirOK := false, false
	for !mineOK || !theirOK {
		select {
		case yes := <-s.answer:
			if !yes {
				_ = writeMsg(c, message{Reason: "declined"})
				return errors.New("the numbers didn't match, so nothing was paired")
			}
			if writeMsg(c, message{OK: true}) != nil {
				return gone
			}
			mineOK = true
			if !theirOK {
				e.pairShow(p, func(x *PairState) { x.Stage = "waiting" })
			}
		case m, open := <-heard:
			if !open {
				return gone
			}
			if m.Reason != "" {
				return errors.New(other.Name + " said the numbers don't match, so nothing was paired")
			}
			theirOK = true
			if !m.OK {
				return gone
			}
		}
	}
	// Each keeps the other's certificate, and hears about the devices it already has.
	e.mu.Lock()
	news := e.book.news()
	e.mu.Unlock()
	if writeMsg(c, message{News: news}) != nil {
		return gone
	}
	m, open := <-heard
	if !open || m.News == nil {
		return gone
	}
	e.mu.Lock()
	before := e.book.copy()
	e.book.welcome(fp, other, m.News, me)
	delete(e.keys, fp)
	err = e.saveBook()
	e.mu.Unlock()
	if err == nil {
		err = writeMsg(c, message{Done: true})
	}
	if m, open := <-heard; err != nil || !open || !m.Done { // it didn't arrive there, so don't list a device that isn't paired
		e.mu.Lock()
		e.book.undo(before, fp)
		_ = e.saveBook()
		e.mu.Unlock()
		return gone
	}
	return nil
}

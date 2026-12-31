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
	e.mu.Lock()
	old := e.pair
	e.pair = p
	e.mu.Unlock()
	if old != nil && old.sess != nil && old.sess.conn != nil {
		old.sess.conn.Close()
	}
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
				_, _ = e.sock().WriteToUDP(look, a)
			}
			_, _ = e.spread(look, i%5 == 0)
			time.Sleep(2 * time.Second)
		}
	}()
}

func (e *Engine) PairStop() {
	e.mu.Lock()
	p := e.pair
	e.pair = nil
	var c net.Conn
	if p != nil && p.sess != nil {
		c = p.sess.conn
	}
	e.mu.Unlock()
	if c != nil {
		c.Close()
	}
	if p != nil && e.ev.Pair != nil {
		e.ev.Pair(PairState{Stage: "off", Found: []Device{}})
	}
}

func (e *Engine) pairPacket(p *pairing, kind string) []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	// Everyone on the Wi-Fi can read this, so it says only what kind of device it is. The
	// name follows over the encrypted connection.
	b, _ := json.Marshal(pairBeacon{proto, kind, p.id, kindName(osName()), osName(), e.port})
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
		_, _ = e.sock().WriteToUDP(e.pairPacket(p, "here"), from)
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
		if err == nil {
			_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
			err = knock(raw, gatePair, "")
		}
		if err != nil {
			e.pairEnd(p, s, errors.New("couldn't reach "+to.Name))
			return
		}
		defer raw.Close()
		e.mu.Lock()
		s.conn = raw
		e.mu.Unlock()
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

func (e *Engine) pairServe(p *pairing, raw net.Conn) {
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
	}
	e.mu.Unlock()
	e.sendDevices()
	e.Refresh()
}

// pairCode is the number both screens show. The side that connects commits to its random
// value before seeing the other's, so a device in the middle gets one blind guess in a million.
func pairCode(client, server string, nc, ns []byte) string {
	h := sha256.New()
	h.Write([]byte("wifihole-pair-2|" + client + "|" + server + "|"))
	h.Write(nc)
	h.Write(ns)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(h.Sum(nil))%1000000)
}

func (e *Engine) pairTalk(p *pairing, s *pairSess, c *tls.Conn, client bool, first message) error {
	gone := errors.New("the other device stopped pairing. Start again on both")
	_, me, name := e.me()
	member := e.circleCopy().paired()
	nonce := random(32)
	var them, nm message
	var err error
	if client {
		if c.Handshake() != nil {
			return gone
		}
		sum := sha256.Sum256(nonce)
		if writeMsg(c, message{V: proto, ID: p.id, Name: name, OS: osName(), Member: member, Commit: hex.EncodeToString(sum[:])}) != nil {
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
		if writeMsg(c, message{V: proto, Name: name, OS: osName(), Member: member, Nonce: hex.EncodeToString(nonce)}) != nil {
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
	other := Member{shortName(them.Name), osLabel(them.OS), ""}
	if member && them.Member {
		e.mu.Lock()
		_, known := e.circle.Members[fp]
		e.mu.Unlock()
		if known {
			return errors.New(other.Name + " is already paired with this device")
		}
		return errors.New("both devices are already paired with others. On one of them, open Settings and choose Forget all devices, then pair again")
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
	heard := make(chan message, 2)
	go func() {
		for i := 0; i < 2; i++ {
			m, err := readMsg(c, maxFrame)
			if err != nil {
				close(heard)
				return
			}
			heard <- m
			if !m.OK {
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
	if holds(client, member, them.Member) {
		e.mu.Lock()
		var before *Circle
		if e.circle != nil {
			before = e.circle.copy()
		}
		undo := func() error { // it never arrived, so don't list a device that isn't paired
			e.mu.Lock()
			e.circle = before
			_ = e.saveCircle()
			e.mu.Unlock()
			return gone
		}
		if e.circle == nil {
			e.circle = &Circle{Epoch: 1, Key: hex.EncodeToString(random(32)), Members: map[string]Member{}}
		}
		e.circle.Members[me] = Member{name, osName(), e.kind}
		e.circle.Members[fp] = other
		err := e.saveCircle()
		st := e.circle.copy()
		e.mu.Unlock()
		if err != nil {
			return err
		}
		if writeMsg(c, message{State: st}) != nil {
			return undo()
		}
		if m, open := <-heard; !open || !m.Done {
			return undo()
		}
		return nil
	}
	m, open := <-heard
	if !open || !m.State.valid() {
		return gone
	}
	if _, ok := m.State.Members[me]; !ok {
		return gone
	}
	e.mu.Lock()
	e.circle = m.State.copy()
	err = e.saveCircle()
	e.mu.Unlock()
	if err != nil {
		return err
	}
	_ = writeMsg(c, message{Done: true})
	return nil
}

// holds says whether this side hands over the key: whoever has one, or else the side that connected.
func holds(client, mine, theirs bool) bool { return mine || !theirs && client }

package core

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"time"
)

type fileInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Time int64  `json:"time,omitempty"`
}

// message is every control frame in the protocol; see PROTOCOL.md for the order.
type message struct {
	V      int        `json:"v,omitempty"`
	Kind   string     `json:"kind,omitempty"` // send, sync
	Name   string     `json:"name,omitempty"`
	OS     string     `json:"os,omitempty"`
	Proof  string     `json:"proof,omitempty"`
	State  *Circle    `json:"state,omitempty"`
	Files  []fileInfo `json:"files,omitempty"`
	Again  bool       `json:"again,omitempty"` // reconnecting by itself
	Send   string     `json:"send,omitempty"`  // the sender's own id for this transfer
	File   int        `json:"file,omitempty"`
	Offset int64      `json:"offset,omitempty"`
	Tail   string     `json:"tail,omitempty"`
	Go     bool       `json:"go,omitempty"`
	Done   bool       `json:"done,omitempty"`
	Reason string     `json:"reason,omitempty"`
	Need   int64      `json:"need,omitempty"`
	// pairing
	ID     string `json:"id,omitempty"`
	Member bool   `json:"member,omitempty"`
	Commit string `json:"commit,omitempty"`
	Nonce  string `json:"nonce,omitempty"`
	OK     bool   `json:"ok,omitempty"`
}

func frame(m message) ([]byte, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if len(b) > maxFrame {
		return nil, errors.New("too many files at once; zip the folder first")
	}
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...), nil
}

func writeMsg(w io.Writer, m message) error {
	b, err := frame(m)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func readMsg(r io.Reader, limit uint32) (message, error) {
	var m message
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return m, err
	}
	n := binary.BigEndian.Uint32(h[:])
	if n > limit {
		return m, errors.New("message too large")
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(n)))
	if err != nil {
		return m, err
	}
	if len(b) != int(n) {
		return m, io.ErrUnexpectedEOF
	}
	return m, json.Unmarshal(b, &m)
}

func random(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// lost means the connection broke, so the transfer can continue later.
type lost struct{ msg string }

func (l lost) Error() string { return l.msg }

// refusal is a reason given by the other device.
type refusal struct {
	reason string
	need   int64
}

func (r refusal) Error() string { return r.reason }

const (
	gateMember = 1
	gatePair   = 2
)

func (e *Engine) dial(addr string, port int) (net.Conn, error) {
	d := net.Dialer{Timeout: 6 * time.Second}
	tries := 1
	if e.phone != nil { // one that has just joined the Wi-Fi may not be able to use it yet
		tries, d.Timeout = 4, 2500*time.Millisecond
	}
	var err error
	for i := 0; i < tries; i++ {
		d.Control = nil
		if i%2 == 0 {
			d.Control = e.control
		}
		var c net.Conn
		if c, err = d.Dial("tcp4", net.JoinHostPort(addr, strconv.Itoa(port))); err == nil {
			return e.wrap(c), nil
		}
		if i < tries-1 {
			time.Sleep(300 * time.Millisecond)
		}
	}
	return nil, err
}

func (e *Engine) wrap(c net.Conn) net.Conn {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.testWrap != nil {
		return e.testWrap(c)
	}
	return c
}

// knock answers the question every listener asks before it shows anything about itself.
// Without the key there is no reply at all, so scanning the network reveals nobody.
func knock(c net.Conn, kind byte, key string) error {
	var q [16]byte
	if _, err := io.ReadFull(c, q[:]); err != nil {
		return err
	}
	a := make([]byte, 33)
	a[0] = kind
	if kind == gateMember {
		copy(a[1:], derive(key, "gate", hex.EncodeToString(q[:])))
	}
	_, err := c.Write(a)
	return err
}

// connect opens a secure connection to one of my devices and swaps news about the others.
func (e *Engine) connect(p Peer, kind string) (*tls.Conn, error) {
	if !onLAN(net.ParseIP(p.Addr), e.localNets()) {
		return nil, lost{p.Name + " isn't on this Wi-Fi"}
	}
	e.mu.Lock()
	sure := e.circle.sure(p.ID)
	e.mu.Unlock()
	if !sure { // it learns nothing from this device before it is approved
		return nil, refusal{"unapproved here", 0}
	}
	raw, err := e.dial(p.Addr, p.Port)
	if err != nil {
		return nil, lost{"couldn't reach " + p.Name + ". Check that Wifihole is open there and that a firewall isn't blocking it"}
	}
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	cert, me, name := e.me()
	c := tls.Client(raw, tlsConfig(cert))
	broken := lost{"couldn't make a secure connection to " + p.Name}
	if err := knock(raw, gateMember, p.key); err != nil {
		raw.Close()
		return nil, broken
	}
	if err := c.Handshake(); err != nil {
		raw.Close()
		return nil, broken
	}
	fp, err := peerFingerprint(c)
	if err != nil || fp != p.ID {
		raw.Close()
		return nil, errors.New("a different device answered, so nothing was sent")
	}
	err = writeMsg(c, message{V: proto, Kind: kind, Name: name, OS: osName(), State: e.circleCopy(),
		Proof: hex.EncodeToString(derive(p.key, "member", "c", me, fp))})
	if err != nil {
		c.Close()
		return nil, broken
	}
	m, err := readMsg(c, maxFrame)
	if err != nil {
		c.Close()
		return nil, broken
	}
	if m.Reason != "" {
		c.Close()
		return nil, refusal{m.Reason, 0}
	}
	if no := e.admit(fp, p.key, m, "s", me, fp); no != "" {
		c.Close()
		return nil, refusal{no, 0}
	}
	e.absorb(m.State, fp)
	return c, nil
}

func (e *Engine) syncWith(p Peer) {
	if c, err := e.connect(p, "sync"); err == nil {
		c.Close()
	}
}

func (e *Engine) listenTCP(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		// Refused before a single byte is read if it isn't from this Wi-Fi.
		ip := c.RemoteAddr().(*net.TCPAddr).IP
		if !onLAN(ip, e.localNets()) {
			c.Close()
			continue
		}
		from := ip.String()
		e.mu.Lock()
		// The limit for each address keeps one device from holding every place in the queue.
		busy := e.pending >= 16 || e.byAddr[from] >= 6 || e.circle == nil && e.pair == nil
		if !busy {
			e.pending++
			e.byAddr[from]++
		}
		e.mu.Unlock()
		if busy {
			c.Close()
			continue
		}
		go e.greet(e.wrap(c), from)
	}
}

func (e *Engine) greet(raw net.Conn, from string) {
	held := true
	release := func() {
		if held {
			held = false
			e.mu.Lock()
			e.pending--
			if e.byAddr[from]--; e.byAddr[from] <= 0 {
				delete(e.byAddr, from)
			}
			e.mu.Unlock()
		}
	}
	defer release()
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	q := random(16)
	a := make([]byte, 33)
	if _, err := raw.Write(q); err != nil {
		return
	}
	if _, err := io.ReadFull(raw, a); err != nil {
		return
	}
	if a[0] == gatePair {
		e.mu.Lock()
		p := e.pair
		e.mu.Unlock()
		if p != nil {
			release()
			e.pairServe(p, raw)
		}
		return
	}
	key := ""
	for _, k := range e.circleCopy().keys() {
		if hmac.Equal(derive(k, "gate", hex.EncodeToString(q)), a[1:]) {
			key = k
			break
		}
	}
	if a[0] != gateMember || key == "" {
		return
	}
	cert, me, name := e.me()
	c := tls.Server(raw, tlsConfig(cert))
	defer c.Close()
	if err := c.Handshake(); err != nil {
		return
	}
	fp, err := peerFingerprint(c)
	if err != nil {
		return
	}
	m, err := readMsg(c, maxFrame)
	if err != nil {
		return
	}
	if m.V != proto {
		_ = writeMsg(c, message{Reason: "version"})
		return
	}
	if no := e.admit(fp, key, m, "c", fp, me); no != "" {
		_ = writeMsg(c, message{Reason: no})
		return
	}
	mine := e.circleCopy()
	if writeMsg(c, message{V: proto, Name: name, OS: osName(), State: mine, Proof: hex.EncodeToString(derive(key, "member", "s", fp, me))}) != nil {
		return
	}
	e.absorb(m.State, fp)
	if m.Kind == "send" {
		release()
		e.receive(c, fp, shortName(m.Name))
	}
}

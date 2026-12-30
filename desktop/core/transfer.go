package core

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

var errStopped = errors.New("The transfer stopped. The other device cancelled it or left the Wi-Fi.")

type fileInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// message is every control frame in the protocol; see PROTOCOL.md for the order.
type message struct {
	V      int        `json:"v,omitempty"`
	Name   string     `json:"name,omitempty"`
	OS     string     `json:"os,omitempty"`
	Commit string     `json:"commit,omitempty"`
	Nonce  string     `json:"nonce,omitempty"`
	Files  []fileInfo `json:"files,omitempty"`
	Accept bool       `json:"accept,omitempty"`
	Reason string     `json:"reason,omitempty"`
	Go     bool       `json:"go,omitempty"`
	Done   bool       `json:"done,omitempty"`
}

func writeMsg(w io.Writer, m message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) > maxFrame {
		return errors.New("too many files at once; zip the folder first")
	}
	out := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(out, uint32(len(b)))
	copy(out[4:], b)
	_, err = w.Write(out)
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

// matchCode is the 4-digit number both screens show. The sender commits to its random
// value before seeing the receiver's, so a device in the middle gets one blind guess
// instead of being able to search for a certificate that gives the same number.
func matchCode(sender, receiver string, ns, nr []byte) string {
	h := sha256.New()
	h.Write([]byte("wifihole-v1|" + sender + "|" + receiver + "|"))
	h.Write(ns)
	h.Write(nr)
	return fmt.Sprintf("%04d", binary.BigEndian.Uint32(h.Sum(nil))%10000)
}

func titleOf(files []fileInfo) string {
	top := map[string]bool{}
	first := ""
	for _, f := range files {
		t := cleanPath(f.Name)[0]
		if first == "" {
			first = t
		}
		top[t] = true
	}
	if len(top) > 1 {
		return fmt.Sprintf("%d files", len(files))
	}
	return first
}

func (e *Engine) add(l *live) {
	l.t.ID = hex.EncodeToString(random(8))
	l.t.Started = time.Now().UnixMilli()
	e.mu.Lock()
	e.live[l.t.ID] = l
	e.mu.Unlock()
}

func (e *Engine) update(l *live, f func(*Transfer)) {
	e.mu.Lock()
	if l.ended {
		e.mu.Unlock()
		return
	}
	f(&l.t)
	t := l.t
	if t.Finished() {
		l.ended = true
		delete(e.live, t.ID)
	}
	e.mu.Unlock()
	if e.ev.Transfer != nil {
		e.ev.Transfer(t)
	}
}

func (e *Engine) progress(l *live, n int) {
	e.mu.Lock()
	l.t.Done += int64(n)
	fire := time.Since(l.last) > 120*time.Millisecond && !l.ended
	if fire {
		l.last = time.Now()
	}
	t := l.t
	e.mu.Unlock()
	if fire && e.ev.Transfer != nil {
		e.ev.Transfer(t)
	}
}

func (e *Engine) fail(l *live, err error) {
	e.update(l, func(t *Transfer) { t.State, t.Error = "failed", sentence(err) })
}

func sentence(err error) string {
	s := err.Error()
	var pe *os.PathError
	if errors.As(err, &pe) {
		s = pe.Path + ": " + pe.Err.Error()
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Cancel stops a transfer from either side, at any point.
func (e *Engine) Cancel(id string) {
	e.mu.Lock()
	l := e.live[id]
	e.mu.Unlock()
	if l == nil {
		return
	}
	e.update(l, func(t *Transfer) { t.State, t.Error = "stopped", "You cancelled it." })
	e.mu.Lock()
	c := l.conn
	e.mu.Unlock()
	if c != nil {
		go c.Close()
	}
}

// Answer responds to an incoming request. always remembers the device's certificate.
func (e *Engine) Answer(id string, accept, always bool) {
	e.mu.Lock()
	l := e.live[id]
	if l == nil || l.answer == nil {
		e.mu.Unlock()
		return
	}
	if accept && always {
		e.set.Trusted[l.t.PeerID] = l.t.Peer
		_ = saveSettings(e.dir, e.set)
	}
	e.mu.Unlock()
	select {
	case l.answer <- accept:
	default:
	}
}

// Send starts sending files or folders to a device and returns the transfer's id.
func (e *Engine) Send(peerID string, paths []string) (string, error) {
	e.mu.Lock()
	p := e.peers[peerID]
	e.mu.Unlock()
	if p == nil {
		return "", errors.New("that device is no longer on this Wi-Fi")
	}
	items, err := collect(paths)
	if err != nil {
		return "", err
	}
	files := make([]fileInfo, len(items))
	var total int64
	for i, it := range items {
		files[i] = fileInfo{it.Name, it.Size}
		total += it.Size
	}
	l := &live{t: Transfer{Dir: "out", Peer: p.Name, PeerOS: p.OS, PeerID: p.ID, Title: titleOf(files),
		Names: firstNames(files), Count: len(files), Total: total, State: "connecting"}}
	e.add(l)
	e.update(l, func(*Transfer) {})
	go e.runSend(l, *p, items, files)
	return l.t.ID, nil
}

func firstNames(files []fileInfo) []string {
	var out []string
	for _, f := range files {
		out = append(out, strings.Join(cleanPath(f.Name), "/"))
		if len(out) == 20 {
			break
		}
	}
	return out
}

func (e *Engine) runSend(l *live, p Peer, items []Item, files []fileInfo) {
	if !onLAN(net.ParseIP(p.Addr), e.localNets()) {
		e.fail(l, errors.New("that device is not on this Wi-Fi"))
		return
	}
	raw, err := net.DialTimeout("tcp4", net.JoinHostPort(p.Addr, itoa(p.Port)), 8*time.Second)
	if err != nil {
		e.fail(l, fmt.Errorf("couldn't reach %s. Check that Wifihole is open there and that a firewall isn't blocking it", p.Name))
		return
	}
	c := tls.Client(raw, tlsConfig(e.cert))
	defer c.Close()
	e.mu.Lock()
	l.conn = c
	ended := l.ended
	e.mu.Unlock()
	if ended {
		return
	}
	_ = c.SetDeadline(time.Now().Add(idleLimit))
	if err := c.Handshake(); err != nil {
		e.fail(l, errors.New("couldn't make a secure connection"))
		return
	}
	if fp, err := peerFingerprint(c); err != nil || fp != p.ID {
		e.fail(l, errors.New("a different device answered, so nothing was sent"))
		return
	}
	ns := random(32)
	commit := sha256.Sum256(ns)
	e.mu.Lock()
	name := e.set.Name
	e.mu.Unlock()
	if err := writeMsg(c, message{V: proto, Name: name, OS: osName(), Commit: hex.EncodeToString(commit[:]), Files: files}); err != nil {
		e.fail(l, errStopped)
		return
	}
	m, err := readMsg(c, 4096)
	nr, herr := hex.DecodeString(m.Nonce)
	if err == nil && m.Reason != "" {
		e.update(l, func(t *Transfer) { t.State, t.Error = "declined", reasonText(m.Reason, p.Name) })
		return
	}
	if err != nil || herr != nil || len(nr) != 32 {
		e.fail(l, errStopped)
		return
	}
	if err := writeMsg(c, message{Nonce: hex.EncodeToString(ns)}); err != nil {
		e.fail(l, errStopped)
		return
	}
	code := matchCode(e.fp, p.ID, ns, nr)
	e.update(l, func(t *Transfer) { t.State, t.Code = "waiting", code })
	_ = c.SetDeadline(time.Now().Add(askLimit + 15*time.Second))
	m, err = readMsg(c, 4096)
	if err != nil {
		e.fail(l, errStopped)
		return
	}
	if !m.Accept {
		e.update(l, func(t *Transfer) { t.State, t.Error = "declined", reasonText(m.Reason, p.Name) })
		return
	}
	_ = c.SetDeadline(time.Now().Add(idleLimit))
	if err := writeMsg(c, message{Go: true}); err != nil {
		e.fail(l, errStopped)
		return
	}
	e.update(l, func(t *Transfer) { t.State = "active" })
	buf := make([]byte, chunk)
	for _, it := range items {
		if err := e.sendFile(l, c, it, buf); err != nil {
			e.fail(l, err)
			return
		}
	}
	_ = c.SetDeadline(time.Now().Add(2 * idleLimit))
	m, err = readMsg(c, 4096)
	if err != nil || !m.Done {
		if m.Reason != "" {
			e.fail(l, errors.New(reasonText(m.Reason, p.Name)))
		} else {
			e.fail(l, errStopped)
		}
		return
	}
	e.update(l, func(t *Transfer) { t.State, t.Done = "done", t.Total })
}

func (e *Engine) sendFile(l *live, c net.Conn, it Item, buf []byte) error {
	f, err := os.Open(it.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	for left := it.Size; left > 0; {
		n := int64(len(buf))
		if left < n {
			n = left
		}
		k, err := io.ReadFull(f, buf[:n])
		if err != nil {
			return fmt.Errorf("%s changed while it was being sent", it.Name)
		}
		_ = c.SetDeadline(time.Now().Add(idleLimit))
		if _, err := c.Write(buf[:k]); err != nil {
			return errStopped
		}
		left -= int64(k)
		e.progress(l, k)
	}
	return nil
}

func reasonText(r, name string) string {
	switch r {
	case "busy":
		return name + " has too many requests waiting."
	case "timeout":
		return name + " didn't answer in time."
	case "hidden":
		return name + " is hidden and isn't accepting files."
	case "storage":
		return name + " couldn't save the files. Its storage may be full."
	case "version":
		return name + " has a different version of Wifihole. Update both."
	}
	return name + " declined."
}

func (e *Engine) listenTCP() {
	for {
		c, err := e.tcp.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		// Refused before a single byte is read if it isn't from this Wi-Fi.
		if !onLAN(c.RemoteAddr().(*net.TCPAddr).IP, e.localNets()) {
			c.Close()
			continue
		}
		e.mu.Lock()
		busy := e.pending >= 6
		if !busy {
			e.pending++
		}
		e.mu.Unlock()
		if busy {
			c.Close()
			continue
		}
		go e.receive(c)
	}
}

func (e *Engine) receive(raw net.Conn) {
	release := func() { e.mu.Lock(); e.pending--; e.mu.Unlock() }
	held := true
	defer func() {
		if held {
			release()
		}
	}()
	c := tls.Server(raw, tlsConfig(e.cert))
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if c.Handshake() != nil {
		return
	}
	fp, err := peerFingerprint(c)
	if err != nil {
		return
	}
	offer, err := readMsg(c, maxFrame)
	if err != nil {
		return
	}
	e.mu.Lock()
	vis := e.set.Visible
	_, trusted := e.set.Trusted[fp]
	folder := e.set.Folder
	asking := 0
	for _, o := range e.live {
		if o.answer != nil && o.t.State == "waiting" {
			asking++
			if o.t.PeerID == fp { // one question at a time from each device
				asking = 99
			}
		}
	}
	e.mu.Unlock()
	refuse := ""
	switch {
	case offer.V != proto:
		refuse = "version"
	case !vis:
		refuse = "hidden"
	case asking >= 3:
		refuse = "busy"
	}
	if refuse != "" {
		_ = writeMsg(c, message{Reason: refuse})
		return
	}
	var total int64
	for _, f := range offer.Files {
		if f.Size < 0 || f.Size > 1<<50 {
			return
		}
		total += f.Size
	}
	if len(offer.Files) == 0 || len(offer.Files) > maxFiles || total > 1<<50 {
		return
	}
	nr := random(32)
	if writeMsg(c, message{Nonce: hex.EncodeToString(nr)}) != nil {
		return
	}
	m, err := readMsg(c, 4096)
	ns, herr := hex.DecodeString(m.Nonce)
	sum := sha256.Sum256(ns)
	if err != nil || herr != nil || len(ns) != 32 || hex.EncodeToString(sum[:]) != offer.Commit {
		return
	}

	l := &live{conn: c, answer: make(chan bool, 1), t: Transfer{Dir: "in", Peer: shortName(offer.Name), PeerOS: osLabel(offer.OS),
		PeerID: fp, Code: matchCode(fp, e.fp, ns, nr), Title: titleOf(offer.Files), Names: firstNames(offer.Files),
		Count: len(offer.Files), Total: total, State: "waiting"}}
	if trusted {
		l.t.State = "active"
		l.answer <- true
	}
	e.add(l)
	e.update(l, func(*Transfer) {})
	release()
	held = false

	// The sender says "go" only after we accept, so anything earlier means it gave up.
	_ = c.SetDeadline(time.Now().Add(askLimit + 30*time.Second))
	start := make(chan error, 1)
	go func() {
		m, err := readMsg(c, 4096)
		if err == nil && !m.Go {
			err = errStopped
		}
		start <- err
	}()
	timer := time.NewTimer(askLimit)
	defer timer.Stop()
	select {
	case yes := <-l.answer:
		if !yes {
			_ = writeMsg(c, message{Reason: "declined"})
			e.update(l, func(t *Transfer) { t.State, t.Error = "declined", "You declined." })
			return
		}
	case <-start:
		e.update(l, func(t *Transfer) { t.State, t.Error = "stopped", t.Peer+" cancelled." })
		return
	case <-timer.C:
		_ = writeMsg(c, message{Reason: "timeout"})
		e.update(l, func(t *Transfer) { t.State, t.Error = "stopped", "No answer in time." })
		return
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		_ = writeMsg(c, message{Reason: "storage"})
		e.fail(l, err)
		return
	}
	if writeMsg(c, message{Accept: true}) != nil {
		e.fail(l, errStopped)
		return
	}
	e.update(l, func(t *Transfer) { t.State = "active" })
	if err := <-start; err != nil {
		e.fail(l, errStopped)
		return
	}
	s := &saver{root: folder, tops: map[string]string{}}
	r := &idleReader{c}
	for _, f := range offer.Files {
		if err := s.save(f.Name, f.Size, r, func(n int) { e.progress(l, n) }); err != nil {
			e.fail(l, err)
			return
		}
	}
	_ = c.SetDeadline(time.Now().Add(idleLimit))
	_ = writeMsg(c, message{Done: true})
	e.update(l, func(t *Transfer) { t.State, t.Done, t.Paths = "done", t.Total, s.kept })
}

type idleReader struct{ c net.Conn }

func (r *idleReader) Read(b []byte) (int, error) {
	_ = r.c.SetDeadline(time.Now().Add(idleLimit))
	return r.c.Read(b)
}

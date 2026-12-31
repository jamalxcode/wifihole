package core

import (
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type live struct {
	t     Transfer
	conn  net.Conn
	stop  bool // cancelled here
	ended bool
	last  time.Time
	over  chan struct{} // closed when the goroutine behind it has finished
	key   string
	from  string // the sender's id for it
}

// parked is an incoming transfer whose sender disappeared.
type parked struct {
	t      Transfer
	key    string
	folder string
}

// outbox remembers what a transfer was, for Retry.
type outbox struct {
	peer  string
	items func() ([]Item, error)
	at    time.Time
}

func forget(m map[string]time.Time) {
	for k, t := range m {
		if time.Since(t) > time.Hour {
			delete(m, k)
		}
	}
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

func (e *Engine) emit(t Transfer) {
	if e.ev.Transfer != nil {
		e.ev.Transfer(t)
	}
}

func (e *Engine) begin(l *live) {
	l.over = make(chan struct{})
	e.mu.Lock()
	e.seq++
	l.t.Seq = e.seq
	e.live[l.t.ID] = l
	t := l.t
	e.mu.Unlock()
	e.emit(t)
}

func (e *Engine) update(l *live, f func(*Transfer)) {
	e.mu.Lock()
	if l.ended {
		e.mu.Unlock()
		return
	}
	f(&l.t)
	e.seq++
	l.t.Seq = e.seq
	t := l.t
	if t.Finished() {
		l.ended = true
		if e.live[t.ID] == l {
			delete(e.live, t.ID)
		}
	}
	e.mu.Unlock()
	e.emit(t)
}

func (e *Engine) progress(l *live, n int) {
	e.mu.Lock()
	l.t.Done += int64(n)
	fire := time.Since(l.last) > 120*time.Millisecond && !l.ended
	if fire {
		l.last = time.Now()
		e.seq++
		l.t.Seq = e.seq
	}
	t := l.t
	e.mu.Unlock()
	if fire {
		e.emit(t)
	}
}

func (e *Engine) stopping(l *live) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return l.stop
}

func (e *Engine) setConn(l *live, c net.Conn) {
	e.mu.Lock()
	l.conn = c
	e.mu.Unlock()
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
	if r, n := utf8.DecodeRuneInString(s); n > 0 { // it can start with a name in any language
		s = string(unicode.ToUpper(r)) + s[n:]
	}
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

func bytesText(n int64) string {
	u, v, i := []string{"B", "kB", "MB", "GB", "TB"}, float64(n), 0
	for v >= 1000 && i < 4 {
		v /= 1000
		i++
	}
	if i > 0 && v < 10 {
		return fmt.Sprintf("%.1f %s", v, u[i])
	}
	return fmt.Sprintf("%.0f %s", v, u[i])
}

// explain turns the other device's reason into words.
func explain(r refusal, name string) (state, text string) {
	switch r.reason {
	case "cancelled":
		return "stopped", name + " cancelled it."
	case "space":
		return "failed", name + " is short of storage. Free up " + bytesText(r.need) + " there, then retry."
	case "duplicate":
		return "failed", name + " is already receiving these same files."
	case "storage":
		return "failed", name + " couldn't save the files to its storage."
	case "changed":
		return "failed", "A file changed on " + name + " while it was being sent."
	case "unreadable":
		return "failed", name + " couldn't read one of the files."
	case "unpaired":
		return "failed", name + " is no longer paired with this device. Pair them again."
	case "unapproved":
		return "failed", name + " hasn't approved this device yet. Approve it there, then retry."
	case "unapproved here":
		return "failed", "Approve " + name + " on this device first."
	case "version":
		return "failed", name + " has a different version of Wifihole. Update both."
	}
	return "failed", name + " couldn't take the files."
}

// Cancel stops a transfer from either side, and tells the other device that it was on purpose.
func (e *Engine) Cancel(id string) {
	e.mu.Lock()
	l, p := e.live[id], e.parked[id]
	if p != nil {
		delete(e.parked, id)
		e.refused[p.key] = time.Now()
		e.seq++
		p.t.Seq, p.t.State, p.t.Error = e.seq, "stopped", "You cancelled it."
	}
	if l != nil {
		l.stop = true
		if l.t.Dir == "in" {
			e.refused[l.key] = time.Now()
		}
	}
	e.mu.Unlock()
	if p != nil {
		e.dropJob(p.folder, p.key)
		e.emit(p.t)
	}
	if l == nil {
		return
	}
	e.update(l, func(t *Transfer) { t.State, t.Error = "stopped", "You cancelled it." })
	time.AfterFunc(2*time.Second, func() {
		e.mu.Lock()
		c := l.conn
		e.mu.Unlock()
		if c != nil {
			c.Close()
		}
	})
}

// cut ends every transfer with a device that isn't approved here any more, at once.
func (e *Engine) cut() {
	e.mu.Lock()
	why := func(t *Transfer) {
		r := "unpaired"
		if _, ok := e.book.Friends[t.PeerID]; ok {
			r = "unapproved here"
		}
		t.State, t.Error = explain(refusal{r, 0}, t.Peer)
	}
	var conns []net.Conn
	var news []Transfer
	for id, l := range e.live {
		if e.book.sure(l.t.PeerID) {
			continue
		}
		l.stop, l.ended = true, true
		if l.conn != nil {
			conns = append(conns, l.conn)
		}
		why(&l.t)
		e.seq++
		l.t.Seq = e.seq
		news = append(news, l.t)
		delete(e.live, id)
	}
	var drop []*parked
	for id, p := range e.parked {
		if e.book.sure(p.t.PeerID) {
			continue
		}
		why(&p.t)
		e.seq++
		p.t.Seq = e.seq
		news = append(news, p.t)
		drop = append(drop, p)
		delete(e.parked, id)
	}
	e.mu.Unlock()
	for _, c := range conns {
		hangUp(c)
	}
	for _, p := range drop {
		e.dropJob(p.folder, p.key)
	}
	for _, t := range news {
		e.emit(t)
	}
}

// hangUp closes a connection at once. A polite goodbye can wait on a stuck one.
func hangUp(c net.Conn) {
	if t, ok := c.(*tls.Conn); ok {
		t.NetConn().Close()
	} else {
		c.Close()
	}
}

// Send starts sending files or folders to one of my devices and returns the transfer's id.
func (e *Engine) Send(peerID string, paths []string) (string, error) {
	return e.send(newID(), peerID, func() ([]Item, error) { return collect(paths) })
}

func newID() string { return hex.EncodeToString(random(8)) }

// CanRetry says whether Retry would do anything.
func (e *Engine) CanRetry(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.sent[id]
	return ok
}

// Retry sends the same things again. Whatever already arrived is not sent twice.
func (e *Engine) Retry(id string) error {
	e.mu.Lock()
	o, ok := e.sent[id]
	busy := e.live[id] != nil || e.again[id]
	if ok && !busy {
		e.again[id] = true
	}
	e.mu.Unlock()
	if !ok || busy {
		return nil
	}
	defer func() { e.mu.Lock(); delete(e.again, id); e.mu.Unlock() }()
	_, err := e.send(id, o.peer, o.items)
	return err
}

func (e *Engine) send(id, peerID string, find func() ([]Item, error)) (string, error) {
	e.mu.Lock()
	p := e.peers[peerID]
	name := "that device"
	if f, ok := e.book.Friends[peerID]; ok {
		name = f.Name
	}
	e.mu.Unlock()
	if p == nil {
		return "", errors.New(name + " isn't on this Wi-Fi right now. Open Wifihole there first.")
	}
	items, err := find()
	if err != nil {
		return "", err
	}
	files := make([]fileInfo, len(items))
	var total int64
	for i, it := range items {
		files[i] = fileInfo{it.Name, it.Size, it.Time}
		total += it.Size
	}
	l := &live{t: Transfer{ID: id, Dir: "out", Peer: p.Name, PeerID: p.ID, Title: titleOf(files), Count: len(files), Total: total, State: "connecting"}}
	if len(items) == 1 && items[0].path != "" {
		l.t.Paths = []string{items[0].path} // for its small picture
	}
	e.mu.Lock()
	if len(e.sent) > 100 {
		for k, o := range e.sent {
			if time.Since(o.at) > time.Hour && e.live[k] == nil {
				delete(e.sent, k)
			}
		}
	}
	e.sent[id] = outbox{peerID, find, time.Now()}
	e.mu.Unlock()
	e.begin(l)
	go func() {
		defer close(l.over)
		e.runSend(l, *p, items, files)
	}()
	return id, nil
}

// runSend keeps at it: if the Wi-Fi drops, it waits for the device to return and carries on.
func (e *Engine) runSend(l *live, p Peer, items []Item, files []fileInfo) {
	began := false
	since := time.Now()
	for try := 0; ; try++ {
		moved, err := e.attempt(l, p, items, files, try > 0)
		e.setConn(l, nil)
		if e.stopping(l) {
			return
		}
		if err == nil {
			e.update(l, func(t *Transfer) { t.State, t.Done = "done", t.Total })
			return
		}
		var no refusal
		if errors.As(err, &no) {
			state, text := explain(no, p.Name)
			e.update(l, func(t *Transfer) { t.State, t.Error = state, text })
			return
		}
		var gone lost
		if !errors.As(err, &gone) {
			e.fail(l, err)
			return
		}
		if moved {
			began, since = true, time.Now()
		}
		if !began && try >= 2 {
			e.fail(l, err)
			return
		}
		if began {
			e.update(l, func(t *Transfer) { t.State = "paused" })
		}
		at := time.Now()
		time.Sleep(500 * time.Millisecond)
		go e.shout("hello", false) // ask now, instead of waiting for its next announcement
		for {
			e.hurry(quickTime)
			if e.stopping(l) {
				return
			}
			e.mu.Lock()
			closed := e.closed
			q := e.peers[p.ID]
			back := q != nil && q.seen.After(at)
			if back {
				p = *q
			}
			patience := e.comeBack
			e.mu.Unlock()
			if closed { // the app is resting, and nothing may look busy meanwhile
				e.fail(l, errors.New(p.Name+" didn't come back. Retry continues where it stopped"))
				return
			}
			if back || !began && time.Since(at) > 5*time.Second {
				break
			}
			if time.Since(since) > patience {
				e.fail(l, errors.New(p.Name+" didn't come back. Retry continues where it stopped"))
				return
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
}

// attempt is one connection's worth of sending. moved says whether any data went out.
func (e *Engine) attempt(l *live, p Peer, items []Item, files []fileInfo, again bool) (moved bool, err error) {
	broken := lost{"the connection to " + p.Name + " was lost"}
	c, err := e.connect(p, "send")
	if err != nil {
		return false, err
	}
	defer c.Close()
	e.setConn(l, c)
	_ = c.SetDeadline(time.Now().Add(idleLimit))
	if b, err := frame(message{Files: files, Again: again, Send: l.t.ID}); err != nil {
		return false, err
	} else if _, err := c.Write(b); err != nil {
		return false, broken
	}
	m, err := readMsg(c, 4096)
	if err != nil {
		return false, broken
	}
	if m.Reason != "" {
		return false, refusal{m.Reason, m.Need}
	}
	at, off := m.File, m.Offset
	if at < 0 || at > len(items) || off < 0 || at < len(items) && off > items[at].Size || at == len(items) && off != 0 {
		return false, errors.New("the other device answered in a way that makes no sense")
	}
	if off > 0 && !sameTail(items[at], off, m.Tail) {
		off = 0
	}
	if writeMsg(c, message{Go: true, File: at, Offset: off}) != nil {
		return false, broken
	}
	var have int64
	for _, f := range files[:at] {
		have += f.Size
	}
	have += off
	e.update(l, func(t *Transfer) { t.State, t.Error, t.Done, t.Resumed = "active", "", have, have })

	// The other device speaks only once more: when it's done, or to say why it stopped.
	_ = c.SetReadDeadline(time.Time{})
	word := make(chan error, 1)
	go func() {
		m, err := readMsg(c, 4096)
		switch {
		case err != nil:
			word <- broken
		case m.Done:
			word <- nil
		default:
			word <- refusal{m.Reason, m.Need}
		}
		_ = c.SetWriteDeadline(time.Now())
	}()
	quit := func(reason string) {
		_ = c.SetWriteDeadline(time.Now().Add(2 * time.Second))
		b, _ := frame(message{Reason: reason})
		_, _ = c.Write(append(make([]byte, 4), b...))
	}
	buf := make([]byte, 4+chunk)
	for i := at; i < len(items); i++ {
		sent, err := e.sendFile(l, c, items[i], off, buf)
		moved = moved || sent
		off = 0
		if err == nil {
			continue
		}
		var gone lost
		if errors.As(err, &gone) {
			select {
			case w := <-word:
				if w == nil {
					w = broken
				}
				return moved, w
			case <-time.After(time.Second):
				return moved, broken
			}
		}
		var no refusal
		if errors.As(err, &no) {
			quit(no.reason)
			if no.reason == "changed" {
				return moved, errors.New(items[i].Name + " changed while it was being sent. Retry to send the new version")
			}
			return moved, errors.New("couldn't read " + items[i].Name)
		}
		return moved, err
	}
	select {
	case w := <-word:
		return true, w
	case <-time.After(2 * idleLimit):
		return true, broken
	}
}

func sameTail(it Item, end int64, want string) bool {
	f, err := it.Open()
	if err != nil {
		return false
	}
	defer f.Close()
	got, err := tailHash(f, end)
	return err == nil && got == want
}

// sendFile sends pieces, each with its length in front. A length of zero means a message
// follows instead, which is how the sender can say that it cancelled.
func (e *Engine) sendFile(l *live, c net.Conn, it Item, off int64, buf []byte) (moved bool, err error) {
	f, err := it.Open()
	if errors.Is(err, errChanged) {
		return false, refusal{"changed", 0}
	} else if err != nil {
		return false, refusal{"unreadable", 0}
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return false, refusal{"unreadable", 0}
	}
	for left := it.Size - off; left > 0; {
		if e.stopping(l) {
			return moved, refusal{"cancelled", 0}
		}
		n := int(min(left, chunk))
		k, err := io.ReadFull(f, buf[4:4+n])
		if err != nil {
			return moved, refusal{"changed", 0}
		}
		binary.BigEndian.PutUint32(buf, uint32(k))
		_ = c.SetWriteDeadline(time.Now().Add(idleLimit))
		if _, err := c.Write(buf[:4+k]); err != nil {
			return moved, lost{"lost"}
		}
		moved = true
		left -= int64(k)
		e.progress(l, k)
	}
	return moved, nil
}

// say gives the sender a reason, then listens briefly so that it isn't lost in a reset.
func say(c *tls.Conn, reason string, need int64) {
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if writeMsg(c, message{Reason: reason, Need: need}) == nil {
		_, _ = io.Copy(io.Discard, c)
	}
}

// alive watches a transfer for a moment to see whether it is really moving.
func (e *Engine) alive(l *live) bool {
	at := func() (int64, bool) { e.mu.Lock(); defer e.mu.Unlock(); return l.t.Done, l.ended }
	start, _ := at()
	for i := 0; i < 15; i++ {
		time.Sleep(200 * time.Millisecond)
		if now, ended := at(); ended {
			return false
		} else if now != start {
			return true
		}
	}
	return false
}

func (e *Engine) receive(c *tls.Conn, fp, name string) {
	_ = c.SetDeadline(time.Now().Add(idleLimit))
	offer, err := readMsg(c, maxFrame)
	if err != nil || len(offer.Files) == 0 || len(offer.Files) > maxFiles {
		return
	}
	var total int64
	for _, f := range offer.Files {
		if f.Size < 0 || f.Size > 1<<50 {
			return
		}
		total += f.Size
	}
	if total > 1<<50 {
		return
	}
	key := jobKey(fp, offer.Files)
	id := "in" + key[:16]
	e.mu.Lock()
	folder := e.set.Folder
	was, no := e.refused[key]
	if !offer.Again {
		delete(e.refused, key)
	}
	forget(e.refused)
	forget(e.arrived)
	e.mu.Unlock()
	if no && offer.Again && time.Since(was) < waitBack+time.Minute {
		say(c, "cancelled", 0)
		return
	}
	l := &live{conn: c, key: key, from: offer.Send, over: make(chan struct{}), t: Transfer{ID: id, Dir: "in", Peer: name, PeerID: fp, Title: titleOf(offer.Files), Count: len(offer.Files), Total: total, State: "connecting"}}
	for { // only one at a time may write to the place where these files wait
		e.mu.Lock()
		before := e.inbox[id]
		if before == nil {
			if !e.book.sure(fp) { // removed a moment ago
				e.mu.Unlock()
				return
			}
			if got, have := e.arrived[key]; have && offer.Again && time.Since(got) < waitBack+time.Minute {
				e.mu.Unlock()
				// Everything is here already. Only the last word got lost, so say it again.
				if writeMsg(c, message{File: len(offer.Files)}) == nil {
					if g, err := readMsg(c, 4096); err == nil && g.Go {
						_ = writeMsg(c, message{Done: true})
					}
				}
				return
			}
			delete(e.parked, id)
			e.seq++
			l.t.Seq = e.seq
			e.inbox[id], e.live[id] = l, l
			t := l.t
			e.mu.Unlock()
			e.emit(t)
			break
		}
		e.mu.Unlock()
		if before.from != offer.Send && e.alive(before) {
			say(c, "duplicate", 0) // sent twice, and the first one is doing fine
			return
		}
		hangUp(before.conn) // the same transfer over a connection that just died
		select {
		case <-before.over:
		case <-time.After(5 * time.Second):
			return
		}
	}
	defer func() {
		e.mu.Lock()
		delete(e.inbox, id)
		e.mu.Unlock()
		close(l.over)
	}()

	j, err := e.openJob(folder, key, offer.Files)
	if err != nil {
		say(c, "storage", 0)
		e.fail(l, err)
		return
	}
	off, tail := j.offset()
	next, have0 := j.at()
	free, err := e.freeSpace(folder)
	e.mu.Lock()
	if e.testFree > 0 {
		free = e.testFree
	}
	e.mu.Unlock()
	if need := total - have0 - off + 50e6 - free; err == nil && need > 0 {
		j.close(have0+off == 0)
		say(c, "space", need)
		e.fail(l, errors.New("not enough storage here. Free up "+bytesText(need)+", then send it again"))
		return
	}
	if writeMsg(c, message{File: next, Offset: off, Tail: tail}) != nil {
		j.close(false)
		e.park(l, folder)
		return
	}
	g, err := readMsg(c, 4096)
	if err != nil || !g.Go || g.File != next || g.Offset != 0 && g.Offset != off {
		j.close(false)
		e.park(l, folder)
		return
	}
	e.update(l, func(t *Transfer) { t.State, t.Done, t.Resumed = "active", have0+g.Offset, have0+g.Offset })
	err = e.take(l, c, j, offer.Files, g.Offset)
	var no2 refusal
	switch {
	case err == nil:
		e.mu.Lock()
		e.arrived[key] = time.Now()
		e.mu.Unlock()
		_ = c.SetDeadline(time.Now().Add(idleLimit))
		if e.testBeforeDone != nil {
			e.testBeforeDone(c)
		}
		_ = writeMsg(c, message{Done: true})
		kept := j.results()
		j.close(true)
		e.update(l, func(t *Transfer) { t.State, t.Done, t.Paths = "done", t.Total, kept })
	case e.stopping(l):
		j.close(true)
		say(c, "cancelled", 0)
	case errors.As(err, &no2):
		j.close(true)
		state, text := explain(no2, name)
		e.update(l, func(t *Transfer) { t.State, t.Error = state, text })
	case errors.As(err, new(lost)):
		j.close(false)
		e.park(l, folder)
	default:
		j.close(false)
		say(c, "storage", 0)
		e.fail(l, err)
	}
}

func (e *Engine) take(l *live, c net.Conn, j job, files []fileInfo, off int64) error {
	gone := lost{"lost"}
	buf := make([]byte, chunk)
	read := func(b []byte) error {
		_ = c.SetReadDeadline(time.Now().Add(idleLimit))
		_, err := io.ReadFull(c, b)
		return err
	}
	for i, _ := j.at(); i < len(files); i++ {
		w, err := j.open(off)
		if err != nil {
			return err
		}
		for left := files[i].Size - off; left > 0; {
			var h [4]byte
			if read(h[:]) != nil {
				return gone
			}
			n := int64(binary.BigEndian.Uint32(h[:]))
			if n == 0 {
				if m, err := readMsg(c, 4096); err == nil && m.Reason != "" {
					return refusal{m.Reason, 0}
				}
				return gone
			}
			if n > chunk || n > left {
				return gone
			}
			if read(buf[:n]) != nil {
				return gone
			}
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			left -= n
			e.progress(l, int(n))
			if e.stopping(l) {
				return gone
			}
		}
		if err := j.finish(); err != nil {
			return err
		}
		off = 0
	}
	return nil
}

// park keeps an unfinished transfer on show while its sender is away.
func (e *Engine) park(l *live, folder string) {
	e.mu.Lock()
	if l.ended {
		e.mu.Unlock()
		return
	}
	l.ended = true
	if e.live[l.t.ID] == l {
		delete(e.live, l.t.ID)
	}
	e.seq++
	l.t.State, l.t.Seq = "paused", e.seq
	p := &parked{l.t, l.key, folder}
	e.parked[l.t.ID] = p
	e.mu.Unlock()
	e.emit(p.t)
	time.AfterFunc(waitBack, func() {
		e.mu.Lock()
		if e.parked[p.t.ID] != p {
			e.mu.Unlock()
			return
		}
		delete(e.parked, p.t.ID)
		e.seq++
		p.t.Seq, p.t.State, p.t.Error = e.seq, "failed", p.t.Peer+" didn't come back. Send it again to continue where it stopped."
		e.mu.Unlock()
		e.emit(p.t)
	})
}

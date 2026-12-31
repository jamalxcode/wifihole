package core

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOnlyThisNetwork(t *testing.T) {
	t.Parallel()
	nets := []*net.IPNet{{IP: net.IPv4(192, 168, 1, 20).To4(), Mask: net.CIDRMask(24, 32)}}
	for ip, want := range map[string]bool{"192.168.1.7": true, "192.168.2.7": false, "10.0.0.1": false, "8.8.8.8": false, "::1": false, "100.101.1.1": false, "192.168.1.255": false} {
		if onLAN(net.ParseIP(ip), nets) != want {
			t.Errorf("%s: want %v", ip, want)
		}
	}
	if b := broadcastOf(nets[0]).String(); b != "192.168.1.255" {
		t.Error(b)
	}
}

func TestNamesCannotEscape(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	in := filepath.Join(root, "in")
	var files []fileInfo
	for _, n := range []string{"../../evil.txt", "/etc/passwd", `C:\Windows\x.dll`, `..\..\y`, "..", "", "a/../../b", "CON.txt", "x\u202Egpj.exe", "a:b", ".incoming/x", strings.Repeat("ص", 300) + ".pdf", "nul"} {
		files = append(files, fileInfo{n, 0, 0})
	}
	j, err := openDiskJob(in, strings.Repeat("a", 64), files)
	if err != nil {
		t.Fatal(err)
	}
	for range files {
		if _, err := j.open(0); err != nil {
			t.Fatal(err)
		}
		if err := j.finish(); err != nil {
			t.Fatal(err)
		}
	}
	j.close(true)
	if e, _ := os.ReadDir(root); len(e) != 1 {
		t.Fatal("something was written outside the folder")
	}
	filepath.Walk(in, func(p string, i os.FileInfo, _ error) error {
		if strings.ContainsAny(i.Name(), "\u202E:") || strings.EqualFold(i.Name(), "con.txt") {
			t.Error("bad name", p)
		}
		return nil
	})
}

// box is one device in a test.
type box struct {
	*Engine
	t    *testing.T
	port int
	dir  string
	mu   sync.Mutex
	news []Transfer
	ps   PairState
	hook func(Transfer)
}

const testTTL = 13 * time.Second

func boot(t *testing.T, dir, name string, port int, others ...int) *box {
	b := prepare(t, dir, name, port, others...)
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	return b
}

func prepare(t *testing.T, dir, name string, port int, others ...int) *box {
	b := &box{t: t, port: port, dir: dir}
	e, err := New(filepath.Join(dir, "conf"), Events{
		Transfer: func(x Transfer) {
			b.mu.Lock()
			b.news = append(b.news, x)
			h := b.hook
			b.mu.Unlock()
			if h != nil {
				h(x)
			}
		},
		Pair: func(p PairState) { b.mu.Lock(); b.ps = p; b.mu.Unlock() },
	})
	if err != nil {
		t.Fatal(err)
	}
	b.Engine = e
	e.slowGap, e.ttl = 4*time.Second, testTTL // so that the tests don't take all day
	e.TestMode(port, others)
	e.SetFolder(filepath.Join(dir, "in"))
	_ = e.change(func(s *Settings) { s.Name = name }) // SetName would speak already, before the test has set everything up
	t.Cleanup(e.Close)
	return b
}

func (b *box) onNews(f func(Transfer)) { b.mu.Lock(); b.hook = f; b.mu.Unlock() }

func (b *box) space(n int64) { b.Engine.mu.Lock(); b.testFree = n; b.Engine.mu.Unlock() }

func (b *box) id() string { b.Engine.mu.Lock(); defer b.Engine.mu.Unlock(); return b.fp }

func (b *box) pairState() PairState { b.mu.Lock(); defer b.mu.Unlock(); return b.ps }

func (b *box) last() Transfer {
	b.mu.Lock()
	defer b.mu.Unlock()
	var x Transfer
	for _, n := range b.news {
		if n.Seq > x.Seq {
			x = n
		}
	}
	return x
}

func until(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 600; i++ {
		if f() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("never happened: " + what)
}

func pairUp(t *testing.T, a, b *box, yesA, yesB bool) {
	t.Helper()
	a.PairStart()
	b.PairStart()
	bn := kindName(osName()) // names are never announced in the open
	id := ""
	until(t, "found "+bn, func() bool {
		for _, d := range a.pairState().Found {
			if d.Name == bn {
				id = d.ID
			}
		}
		return id != ""
	})
	a.PairPick(id)
	until(t, "codes", func() bool { return a.pairState().Stage == "code" && b.pairState().Stage == "code" })
	if x, y := a.pairState().Code, b.pairState().Code; x != y || len(x) != 6 {
		t.Fatal("codes differ", x, y)
	}
	a.PairConfirm(yesA)
	b.PairConfirm(yesB)
}

func paired(t *testing.T, a, b *box) {
	t.Helper()
	pairUp(t, a, b, true, true)
	until(t, "paired", func() bool { return a.pairState().Stage == "done" && b.pairState().Stage == "done" })
	until(t, "online", func() bool { return a.online(b) && b.online(a) })
}

func (b *box) bookCopy() Book { b.Engine.mu.Lock(); defer b.Engine.mu.Unlock(); return b.book.copy() }

func (b *box) keyWith(o *box) string {
	b.Engine.mu.Lock()
	defer b.Engine.mu.Unlock()
	return b.pairKey(o.fp)
}

// asks returns who brought o in, "" if that isn't known, or "-" if o needs no approval here.
func (b *box) asks(o *box) string {
	for _, d := range b.Devices() {
		if d.ID == o.id() && d.Ask {
			return d.By
		}
	}
	return "-"
}

func (b *box) online(o *box) bool {
	for _, d := range b.Devices() {
		if d.ID == o.fp && d.Online {
			return true
		}
	}
	return false
}

func file(t *testing.T, name string, n int) string {
	p := filepath.Join(t.TempDir(), name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	block := random(1 << 20)
	for i := 0; n > 0; i++ {
		block[0], block[1] = byte(i), byte(i>>8) // so that no two pieces are the same
		k := min(n, len(block))
		f.Write(block[:k])
		n -= k
	}
	return p
}

func same(t *testing.T, a, b string) {
	t.Helper()
	x, e1 := digestOf(a)
	y, e2 := digestOf(b)
	if e1 != nil || e2 != nil || x != y {
		t.Error("files differ", e1, e2)
	}
}

func digestOf(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

func TestPairOnceThenThirdJoins(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 48901, 48902, 48903), boot(t, d[1], "B", 48902, 48901, 48903)
	paired(t, a, b)
	c := boot(t, d[2], "C", 48903, 48901, 48902)
	paired(t, c, b) // C has never met A
	until(t, "A asks about C", func() bool { return a.asks(c) == "B" && c.online(a) && a.online(c) })
	f := file(t, "x.bin", 3<<20)
	// Until somebody says yes on A, nothing goes in or out.
	if _, err := c.Send(a.fp, []string{f}); err != nil {
		t.Fatal(err)
	}
	until(t, "A refuses it", func() bool { return c.last().State == "failed" && strings.Contains(c.last().Error, "hasn't approved") })
	if _, err := a.Send(c.fp, []string{f}); err != nil {
		t.Fatal(err)
	}
	until(t, "A doesn't send either", func() bool { return a.last().State == "failed" && strings.Contains(a.last().Error, "Approve C") })
	if _, err := os.Stat(filepath.Join(d[0], "in", "x.bin")); err == nil {
		t.Fatal("a device that nobody approved could send")
	}
	// The question survives a restart.
	a.Close()
	a = boot(t, d[0], "A", 48901, 48902, 48903)
	until(t, "A still asks", func() bool { return a.asks(c) == "B" && a.online(b) })
	if b.asks(c) != "-" || c.asks(a) != "-" || c.asks(b) != "-" {
		t.Error("asked about a device that was paired by hand")
	}
	if err := a.Approve(c.fp); err != nil || a.asks(c) != "-" {
		t.Fatal(err)
	}
	until(t, "A and C know each other", func() bool { return a.online(c) && c.online(a) })
	if _, err := c.Send(a.fp, []string{f}); err != nil {
		t.Fatal(err)
	}
	until(t, "arrives without asking", func() bool { return a.last().State == "done" })
	same(t, f, filepath.Join(d[0], "in", "x.bin"))
	// Restart: still paired.
	a.Close()
	a2 := boot(t, d[0], "A", 48901, 48902, 48903)
	until(t, "still paired after a restart", func() bool { return a2.online(b) && b.online(a2) })

	// Remove C while B is switched off. A shuts it out at once. B hears of it later, pauses C
	// and asks.
	b.Close()
	until(t, "B gone", func() bool { return !a2.online(b) })
	a2.Remove(c.fp)
	b2 := boot(t, d[1], "B", 48902, 48901, 48903)
	until(t, "B asks about the removal", func() bool { return b2.asks(c) == "A" })
	n := len(b2.news)
	if _, err := c.Send(b2.fp, []string{f}); err == nil {
		until(t, "paused", func() bool { return c.last().State == "failed" })
	}
	if len(b2.news) != n {
		t.Error("a paused device could send")
	}
	b2.Remove(c.fp)
	time.Sleep(testTTL + 5*time.Second)
	if a2.online(c) || b2.online(c) || len(a2.Devices()) != 1 || len(b2.Devices()) != 1 {
		t.Error("the removed device is still accepted")
	}
	if !a2.online(b2) || !b2.online(a2) {
		t.Error("the remaining two lost each other", a2.online(b2), b2.online(a2), time.Until(a2.quick), len(a2.ears), len(b2.ears), a2.known[b2.fp], b2.known[a2.fp], len(a2.wake))
	}
}

func TestSayingNoPairsNothing(t *testing.T) {
	t.Parallel()
	a, b := boot(t, t.TempDir(), "A", 48911, 48912), boot(t, t.TempDir(), "B", 48912, 48911)
	pairUp(t, a, b, true, false)
	until(t, "both told", func() bool { return a.pairState().Stage == "error" && b.pairState().Stage == "error" })
	if len(a.Devices())+len(b.Devices()) != 0 {
		t.Error("paired anyway")
	}
	if len(a.bookCopy().Friends)+len(b.bookCopy().Friends) != 0 {
		t.Error("kept something")
	}
}

func TestBothTapAtOnce(t *testing.T) {
	t.Parallel()
	a, b := boot(t, t.TempDir(), "A", 48916, 48917), boot(t, t.TempDir(), "B", 48917, 48916)
	a.PairStart()
	b.PairStart()
	until(t, "found", func() bool { return len(a.pairState().Found) == 1 && len(b.pairState().Found) == 1 })
	go a.PairPick(a.pairState().Found[0].ID)
	b.PairPick(b.pairState().Found[0].ID)
	until(t, "one conversation", func() bool {
		x, y := a.pairState(), b.pairState()
		return x.Stage == "code" && y.Stage == "code" && x.Code == y.Code
	})
	a.PairConfirm(true)
	b.PairConfirm(true)
	until(t, "paired", func() bool { return a.online(b) && b.online(a) })
}

func TestBreakAndResume(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 48941, 48942), boot(t, d[1], "B", 48942, 48941)
	paired(t, a, b)
	big, small := file(t, "big.bin", 300<<20), file(t, "small.txt", 10)
	var once sync.Once
	b.onNews(func(x Transfer) {
		if x.State == "active" && x.Done > 60<<20 {
			once.Do(func() { // pull the plug on the connection
				b.Engine.mu.Lock()
				for _, l := range b.live {
					go l.conn.(*tls.Conn).NetConn().Close()
				}
				b.Engine.mu.Unlock()
			})
		}
	})
	if _, err := a.Send(b.fp, []string{small, big}); err != nil {
		t.Fatal(err)
	}
	until(t, "finished by itself", func() bool { return a.last().State == "done" && b.last().State == "done" })
	if x := a.last(); x.Resumed < 50<<20 {
		t.Error("started over instead of continuing", x.Resumed)
	}
	paused := false
	a.mu.Lock()
	for _, n := range a.news {
		paused = paused || n.State == "paused"
	}
	a.mu.Unlock()
	if !paused {
		t.Error("never showed that it was paused")
	}
	same(t, big, filepath.Join(d[1], "in", "big.bin"))
	same(t, small, filepath.Join(d[1], "in", "small.txt"))
	if l, _ := os.ReadDir(filepath.Join(d[1], "in")); len(l) != 2 {
		t.Error("left something behind", l)
	}
}

func TestRetryAfterRestartOfReceiver(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 48951, 48952), boot(t, d[1], "B", 48952, 48951)
	paired(t, a, b)
	a.Engine.mu.Lock()
	a.comeBack = 2 * time.Second
	a.Engine.mu.Unlock()
	big := file(t, "big.bin", 300<<20)
	var once sync.Once
	b.onNews(func(x Transfer) {
		if x.State == "active" && x.Done > 60<<20 {
			once.Do(func() { go b.Close() })
		}
	})
	id, err := a.Send(b.fp, []string{big})
	if err != nil {
		t.Fatal(err)
	}
	until(t, "gives up", func() bool { return a.last().State == "failed" })
	if !strings.Contains(a.last().Error, "didn't come back") {
		t.Error(a.last().Error)
	}
	b2 := boot(t, d[1], "B", 48952, 48951)
	until(t, "back", func() bool { return a.online(b2) })
	if err := a.Retry(id); err != nil {
		t.Fatal(err)
	}
	until(t, "done", func() bool { return a.last().State == "done" && b2.last().State == "done" })
	if a.last().Resumed == 0 {
		t.Error("started over")
	}
	same(t, big, filepath.Join(d[1], "in", "big.bin"))
}

func TestReasons(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 48961, 48962), boot(t, d[1], "B", 48962, 48961)
	paired(t, a, b)
	big := file(t, "big.bin", 400<<20)
	send := func() string {
		id, err := a.Send(b.fp, []string{big})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Not enough room: said before anything is sent.
	b.space(100e6)
	id := send()
	until(t, "space", func() bool { return a.last().State == "failed" })
	if x := a.last(); !strings.Contains(x.Error, "B is short of storage. Free up 369 MB") || x.Done != 0 {
		t.Errorf("%+v", x)
	}
	b.space(0)
	// Cancelled by the receiver.
	b.onNews(func(x Transfer) {
		if x.State == "active" && x.Done > 5<<20 {
			b.Cancel(x.ID)
		}
	})
	a.Retry(id)
	until(t, "receiver cancels", func() bool { return a.last().State == "stopped" })
	if x := a.last(); x.Error != "B cancelled it." {
		t.Error(x.Error)
	}
	b.onNews(nil)
	// Cancelled by the sender.
	a.onNews(func(x Transfer) {
		if x.State == "active" && x.Done > 5<<20 {
			a.Cancel(x.ID)
		}
	})
	send()
	until(t, "sender cancels", func() bool { return b.last().State == "stopped" && b.last().Error == "A cancelled it." })
	a.onNews(nil)
	time.Sleep(300 * time.Millisecond)
	if l, _ := os.ReadDir(filepath.Join(d[1], "in")); len(l) != 0 {
		t.Error("cancelled files left behind", l)
	}
	// The file changes on the way.
	var cut sync.Once
	b.onNews(func(x Transfer) {
		if x.State == "active" && x.Done > 5<<20 {
			cut.Do(func() { os.Truncate(big, 6<<20) })
		}
	})
	send()
	until(t, "changed", func() bool { return a.last().State == "failed" && b.last().State == "failed" })
	if !strings.Contains(a.last().Error, "changed while it was being sent") || !strings.Contains(b.last().Error, "changed on A") {
		t.Error(a.last().Error, b.last().Error)
	}
	// Disk trouble half way.
	os.RemoveAll(filepath.Join(d[1], "in"))
	os.WriteFile(filepath.Join(d[1], "in"), nil, 0o600)
	b.onNews(nil)
	send()
	until(t, "storage", func() bool { return a.last().State == "failed" && strings.Contains(a.last().Error, "couldn't save") })
}

func TestStaysListedWithoutBroadcast(t *testing.T) {
	t.Parallel()
	a, b := boot(t, t.TempDir(), "A", 48971, 48972), boot(t, t.TempDir(), "B", 48972, 48971)
	paired(t, a, b)
	for _, x := range []*box{a, b} {
		x.Engine.mu.Lock()
		x.testTargets, x.testNoCast = nil, true
		x.Engine.mu.Unlock()
	}
	time.Sleep(testTTL + 2*time.Second)
	if !a.online(b) || !b.online(a) {
		t.Error("lost each other")
	}
}

// While pairing, a device found once must stay on the list even if broadcasts don't get through.
func TestPairListIsSteady(t *testing.T) {
	t.Parallel()
	a, b := boot(t, t.TempDir(), "A", 48981, 48982), boot(t, t.TempDir(), "B", 48982, 48981)
	a.PairStart()
	b.PairStart()
	until(t, "found", func() bool { return len(a.pairState().Found) == 1 && len(b.pairState().Found) == 1 })
	for _, x := range []*box{a, b} {
		x.Engine.mu.Lock()
		x.testTargets, x.testNoCast = nil, true
		x.Engine.mu.Unlock()
	}
	for i := 0; i < 30; i++ {
		time.Sleep(500 * time.Millisecond)
		if len(a.pairState().Found) != 1 || len(b.pairState().Found) != 1 {
			t.Fatal("disappeared")
		}
	}
}

// Somebody else on the Wi-Fi must learn nothing: no name, no id, no certificate, no pattern.
func TestStrangerSeesNothing(t *testing.T) {
	t.Parallel()
	a, b := prepare(t, t.TempDir(), "SecretName", 48921, 48922), boot(t, t.TempDir(), "B", 48922, 48921)
	var mu sync.Mutex
	watch := false // only once they are paired
	var heads = map[string]bool{}
	sizes, n := map[int]bool{}, 0
	a.testPost = func(p []byte, _ *net.UDPAddr) {
		mu.Lock()
		defer mu.Unlock()
		if !watch {
			return
		}
		n++
		heads[string(p[:16])], sizes[len(p)] = true, true
		if bytes.Contains(p, []byte("Secret")) || bytes.Contains(p, []byte(a.fp[:16])) || bytes.Contains(p, []byte("wifihole")) {
			t.Error("readable announcement")
		}
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	paired(t, a, b)
	mu.Lock()
	watch = true
	mu.Unlock()
	a.Engine.mu.Lock()
	k, port := a.pairKey(b.fp), a.Engine.port
	a.Engine.mu.Unlock()
	time.Sleep(14 * time.Second)
	mu.Lock()
	if n < 3 || len(heads) < 3 || len(sizes) < 3 {
		t.Error("announcements look alike", n, len(heads), len(sizes))
	}
	mu.Unlock()
	if p := earPort(k, a.fp, today()); p == earPort(k, a.fp, today()+1) || p == earPort(k, b.fp, today()) || port == Port {
		t.Error("ports don't change")
	}
	// Nothing listens on a fixed port once pairing is over.
	if u, err := net.ListenUDP("udp4", &net.UDPAddr{Port: 48921}); err != nil {
		t.Error("the pairing port is still open", err)
	} else {
		u.Close()
	}
	// An hour-old recording must not draw an answer.
	answers := 0
	a.Engine.mu.Lock()
	a.slowGap = time.Hour
	a.quick = time.Time{}
	a.testPost = func([]byte, *net.UDPAddr) { mu.Lock(); answers++; mu.Unlock() }
	a.Engine.mu.Unlock()
	b.Close()
	time.Sleep(5 * time.Second)
	mu.Lock()
	answers = 0
	mu.Unlock()
	old, _ := json.Marshal(beacon{"hello", "B", "mac", "", 48922, 48922, time.Now().Add(-time.Hour).UnixMilli(), "x"})
	c, _ := net.Dial("udp4", fmt.Sprintf("127.0.0.1:%d", earPort(k, a.fp, today())))
	c.Write(seal(k, b.fp, old))
	time.Sleep(time.Second)
	mu.Lock()
	if answers != 0 {
		t.Error("answered a recording")
	}
	mu.Unlock()
	// Knocking without the key gets a random question and then silence.
	raw, err := net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	knock(raw, strings.Repeat("0", 64), b.fp)
	x := tls.Client(raw, &tls.Config{InsecureSkipVerify: true})
	raw.SetDeadline(time.Now().Add(3 * time.Second))
	if x.Handshake() == nil || len(x.ConnectionState().PeerCertificates) > 0 {
		t.Error("showed its certificate to a stranger")
	}
	raw.Close()
}

// Knowing a device's certificate is not enough to speak for it, or to it.
func TestImpostorGetsNothing(t *testing.T) {
	t.Parallel()
	a, b := boot(t, t.TempDir(), "A", 48931, 48932), boot(t, t.TempDir(), "B", 48932, 48931)
	paired(t, a, b)
	c := boot(t, t.TempDir(), "Mum", 48933)
	a.Engine.mu.Lock()
	a.book.Friends[c.fp] = Friend{Name: "Mum", OS: "mac", Cert: c.cert.Certificate[0], Ask: true}
	a.Engine.mu.Unlock()
	fake := Peer{ID: c.fp, Name: "Mum", Addr: "127.0.0.1", Port: b.port2(), seen: time.Now()}
	if _, err := a.connect(fake, "sync"); err == nil || err.Error() != "unapproved here" {
		t.Error("called a device that nobody approved:", err)
	}
	a.Engine.mu.Lock()
	a.book.Friends[c.fp] = Friend{Name: "Mum", OS: "mac", Cert: c.cert.Certificate[0]} // approved, but B answers in its place
	a.Engine.mu.Unlock()
	if _, err := a.connect(fake, "sync"); err == nil || !strings.Contains(err.Error(), "secure connection") {
		t.Error(err)
	}
	// Each pair has a key of its own, the same on both sides.
	if a.keyWith(b) != b.keyWith(a) || a.keyWith(b) == a.keyWith(c) || len(a.keyWith(b)) != 64 {
		t.Error("keys")
	}
}

func (b *box) port2() int { b.Engine.mu.Lock(); defer b.Engine.mu.Unlock(); return b.Engine.port }

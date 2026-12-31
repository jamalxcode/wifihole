package core

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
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
	e.TestMode(port, others)
	e.SetFolder(filepath.Join(dir, "in"))
	e.SetName(name)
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
	d := []string{t.TempDir(), t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 48901, 48902, 48903), boot(t, d[1], "B", 48902, 48901, 48903)
	paired(t, a, b)
	c := boot(t, d[2], "C", 48903, 48901, 48902)
	paired(t, c, b) // C has never met A
	until(t, "A asks about C", func() bool { return a.asks(c) == "B" && c.online(a) })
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

	// Remove C while B is switched off. B must learn it later, and C must be shut out.
	b.Close()
	until(t, "B gone", func() bool { return !a2.online(b) })
	a2.Remove(c.fp)
	b2 := boot(t, d[1], "B", 48902, 48901, 48903)
	until(t, "B learns the new key", func() bool { return b2.circleCopy().Key == a2.circleCopy().Key && len(b2.Devices()) == 1 })
	time.Sleep(peerTTL + 5*time.Second)
	if a2.online(c) || b2.online(c) {
		t.Error("the removed device is still accepted")
	}
	if !a2.online(b2) || !b2.online(a2) {
		t.Error("the remaining two lost each other")
	}
}

func TestSayingNoPairsNothing(t *testing.T) {
	a, b := boot(t, t.TempDir(), "A", 48911, 48912), boot(t, t.TempDir(), "B", 48912, 48911)
	pairUp(t, a, b, true, false)
	until(t, "both told", func() bool { return a.pairState().Stage == "error" && b.pairState().Stage == "error" })
	if len(a.Devices())+len(b.Devices()) != 0 {
		t.Error("paired anyway")
	}
	if a.circleCopy() != nil || b.circleCopy() != nil {
		t.Error("kept a key")
	}
}

func TestBothTapAtOnce(t *testing.T) {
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

// Somebody else on the Wi-Fi must learn nothing: no name, no id, no certificate.
func TestStrangerSeesNothing(t *testing.T) {
	spy, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 48929})
	defer spy.Close()
	a, b := boot(t, t.TempDir(), "SecretName", 48921, 48922), boot(t, t.TempDir(), "B", 48922, 48921)
	paired(t, a, b)
	a.Engine.mu.Lock()
	a.testTargets = append(a.testTargets, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 48929})
	a.Engine.mu.Unlock()
	buf := make([]byte, 4096)
	seen := map[string]bool{}
	size := 0
	for i := 0; i < 3; i++ {
		spy.SetReadDeadline(time.Now().Add(10 * time.Second))
		n, err := spy.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(buf[:n], []byte("Secret")) || bytes.Contains(buf[:n], []byte(a.fp[:16])) || bytes.Contains(buf[:n], []byte("wifihole")) {
			t.Error("readable announcement")
		}
		if size != 0 && n != size {
			t.Error("size varies")
		}
		size = n
		seen[string(buf[:16])] = true
	}
	if len(seen) != 3 {
		t.Error("announcements repeat, so the device can be followed")
	}
	// An hour-old recording must not draw an answer.
	old, _ := json.Marshal(beacon{"hello", b.fp, "B", "mac", 48922, time.Now().Add(-time.Hour).UnixMilli(), "x", ""})
	spy.WriteToUDP(seal(a.circleCopy().Key, old), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 48921})
	a.Engine.mu.Lock()
	a.testTargets = nil
	a.Engine.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	for { // drop what was already on its way
		spy.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		if _, from, err := spy.ReadFromUDP(buf); err != nil {
			break
		} else {
			t.Log("late packet from", from)
		}
	}
	// Knocking without the key gets a random question and then silence.
	for _, kind := range []byte{gateMember, gatePair} {
		c, err := net.Dial("tcp4", "127.0.0.1:48921")
		if err != nil {
			t.Fatal(err)
		}
		knock(c, kind, strings.Repeat("0", 64))
		x := tls.Client(c, &tls.Config{InsecureSkipVerify: true})
		c.SetDeadline(time.Now().Add(3 * time.Second))
		if x.Handshake() == nil || len(x.ConnectionState().PeerCertificates) > 0 {
			t.Error("showed its certificate to a stranger")
		}
		c.Close()
	}
}

// Someone who copied a device's announcement must not receive its files.
func TestImpostorGetsNothing(t *testing.T) {
	a, b := boot(t, t.TempDir(), "A", 48931, 48932), boot(t, t.TempDir(), "B", 48932, 48931)
	paired(t, a, b)
	key := a.circleCopy().Key
	fake := Peer{ID: strings.Repeat("ab", 32), Name: "Mum", Addr: "127.0.0.1", Port: 48932, key: key, seen: time.Now()}
	if _, err := a.connect(fake, "sync"); err == nil || err.Error() != "unapproved here" {
		t.Error("called a device that nobody approved:", err)
	}
	a.Engine.mu.Lock()
	a.circle.Members[fake.ID] = Member{"Mum", "mac", ""} // approved, but somebody else answers in its place
	a.Engine.mu.Unlock()
	if _, err := a.connect(fake, "sync"); err == nil || !strings.Contains(err.Error(), "different device") {
		t.Error(err)
	}
}

func TestBreakAndResume(t *testing.T) {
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
	a, b := boot(t, t.TempDir(), "A", 48971, 48972), boot(t, t.TempDir(), "B", 48972, 48971)
	paired(t, a, b)
	for _, x := range []*box{a, b} {
		x.Engine.mu.Lock()
		x.testTargets = nil
		x.Engine.mu.Unlock()
	}
	time.Sleep(peerTTL + 2*time.Second)
	if !a.online(b) || !b.online(a) {
		t.Error("lost each other")
	}
}

func TestCircleMerge(t *testing.T) {
	k := func(c string) string { return strings.Repeat(c, 64) }
	m := func(l ...string) map[string]Member {
		r := map[string]Member{}
		for _, x := range l {
			r[k(x)] = Member{x, "mac", ""}
		}
		return r
	}
	x := &Circle{Epoch: 2, Key: k("1"), Members: m("a", "b"), Removed: []string{k("c")}, Old: []string{k("0")}}
	y := &Circle{Epoch: 2, Key: k("2"), Members: m("a", "b", "c", "d"), Removed: []string{k("d")}, Old: []string{k("0")}}
	p, q := x.copy(), y.copy()
	p.merge(y, "")
	q.merge(x, "")
	if p.digest() != q.digest() || len(p.Members) != 2 || p.Key != k("2") || !has(p.Old, k("1")) || !has(q.Old, k("1")) {
		t.Errorf("%+v\n%+v", p, q)
	}
	if _, err := hex.DecodeString(p.Key); err != nil {
		t.Error(err)
	}
}

// While pairing, a device found once must stay on the list even if broadcasts don't get through.
func TestPairListIsSteady(t *testing.T) {
	a, b := boot(t, t.TempDir(), "A", 48981, 48982), boot(t, t.TempDir(), "B", 48982, 48981)
	a.PairStart()
	b.PairStart()
	until(t, "found", func() bool { return len(a.pairState().Found) == 1 && len(b.pairState().Found) == 1 })
	for _, x := range []*box{a, b} {
		x.Engine.mu.Lock()
		x.testTargets = nil
		x.Engine.mu.Unlock()
	}
	for i := 0; i < 30; i++ {
		time.Sleep(500 * time.Millisecond)
		if len(a.pairState().Found) != 1 || len(b.pairState().Found) != 1 {
			t.Fatal("disappeared")
		}
	}
}

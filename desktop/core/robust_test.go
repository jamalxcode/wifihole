package core

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The same files sent twice at once must not make the two transfers fight over one place.
func TestSameFilesTwiceAtOnce(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 49001, 49002), boot(t, d[1], "B", 49002, 49001)
	paired(t, a, b)
	big := file(t, "big.bin", 500<<20)
	x, _ := a.Send(b.id(), []string{big})
	until(t, "moving", func() bool { return b.last().Done > 1<<20 })
	y, _ := a.Send(b.id(), []string{big})
	end := map[string]Transfer{}
	until(t, "both finished", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, n := range a.news {
			if n.Finished() {
				end[n.ID] = n
			}
			if n.State == "paused" {
				t.Fatal("they knocked each other out")
			}
		}
		return len(end) == 2
	})
	if end[x].State != "done" {
		t.Errorf("first: %+v", end[x])
	}
	t.Log("second:", end[y].State, end[y].Error)
	same(t, big, filepath.Join(d[1], "in", "big.bin"))
}

// If the connection dies just before the final "done" arrives, nothing may be sent again.
func TestLostGoodbye(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 49011, 49012), boot(t, d[1], "B", 49012, 49011)
	paired(t, a, b)
	f := file(t, "f.bin", 20<<20)
	cut := false
	b.Engine.mu.Lock()
	b.testBeforeDone = func(c *tls.Conn) bool {
		if cut {
			return false
		}
		cut = true
		c.NetConn().Close()
		return true
	}
	b.Engine.mu.Unlock()
	if _, err := a.Send(b.id(), []string{f}); err != nil {
		t.Fatal(err)
	}
	until(t, "sender is satisfied", func() bool { return a.last().State == "done" })
	time.Sleep(300 * time.Millisecond)
	if l, _ := os.ReadDir(filepath.Join(d[1], "in")); len(l) != 1 {
		t.Error("received twice", l)
	}
}

// Every connection dies somewhere between 5 and 40 MB. The files must still arrive whole.
func TestTerribleWifi(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 49021, 49022), boot(t, d[1], "B", 49022, 49021)
	paired(t, a, b)
	a.Engine.mu.Lock()
	a.TestFlaky(5<<20, 40<<20)
	a.Engine.mu.Unlock()
	dir := filepath.Join(t.TempDir(), "Trip")
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	for i := 0; i < 60; i++ {
		os.WriteFile(filepath.Join(dir, "sub", fmt.Sprint(i, ".jpg")), random(rand.IntN(3<<20)), 0o600)
	}
	big := file(t, "big.bin", 120<<20)
	if _, err := a.Send(b.id(), []string{dir, big}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3 && !a.last().Finished(); i++ {
		func() {
			defer func() { recover() }()
			until(&testing.T{}, "", func() bool { return a.last().Finished() })
		}()
	}
	if x := a.last(); x.State != "done" {
		t.Fatalf("%+v", x)
	}
	time.Sleep(300 * time.Millisecond)
	same(t, big, filepath.Join(d[1], "in", "big.bin"))
	for i := 0; i < 60; i++ {
		same(t, filepath.Join(dir, "sub", fmt.Sprint(i, ".jpg")), filepath.Join(d[1], "in", "Trip", "sub", fmt.Sprint(i, ".jpg")))
	}
	if l, _ := os.ReadDir(filepath.Join(d[1], "in", "Trip", "sub")); len(l) != 60 {
		t.Error("extra copies:", len(l))
	}
	cuts := 0
	for _, n := range a.news {
		if n.State == "paused" {
			cuts++
		}
	}
	t.Log("survived", cuts, "cuts")
}

func TestManyAtOnceBothWays(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 49031, 49032), boot(t, d[1], "B", 49032, 49031)
	paired(t, a, b)
	src := t.TempDir()
	for i := 0; i < 5; i++ {
		p := filepath.Join(src, fmt.Sprint("f", i))
		os.WriteFile(p, random(8<<20+i), 0o600)
		if _, err := a.Send(b.id(), []string{p}); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Send(a.id(), []string{p}); err != nil {
			t.Fatal(err)
		}
	}
	until(t, "all idle", func() bool { return !a.Busy() && !b.Busy() })
	for i := 0; i < 5; i++ {
		for _, x := range d {
			same(t, filepath.Join(src, fmt.Sprint("f", i)), filepath.Join(x, "in", fmt.Sprint("f", i)))
		}
	}
}

// Removing the only other device, by choice or by mistake, must not make pairing it again hard.
func TestPairAgainAfterRemoving(t *testing.T) {
	t.Parallel()
	a, b := boot(t, t.TempDir(), "A", 49041, 49042), boot(t, t.TempDir(), "B", 49042, 49041)
	paired(t, a, b)
	a.Remove(b.id())
	time.Sleep(5 * time.Second)
	if len(a.Devices()) != 0 {
		t.Fatal("came back by itself")
	}
	paired(t, a, b)
}

func TestWrongClock(t *testing.T) {
	t.Parallel()
	a, b := boot(t, t.TempDir(), "A", 49051, 49052), boot(t, t.TempDir(), "B", 49052, 49051)
	paired(t, a, b)
	b.Close()
	until(t, "gone", func() bool { return !a.online(b) })
	from := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
	say := func(at time.Time, ip net.IP) {
		a.hear(beacon{"hello", "B", "mac", "", 49052, 49052, at.UnixMilli(), "x"}, b.fp, ip)
	}
	for i := 0; i < 8; i++ { // three hours slow, but it is there
		say(time.Now().Add(-3*time.Hour), from.IP)
		if !a.online(b) {
			t.Fatal("flickers")
		}
		time.Sleep(20 * time.Millisecond)
	}
	say(time.Now(), from.IP)
	say(time.Now().Add(-time.Minute), net.IPv4(127, 0, 0, 9)) // a recording from somewhere else
	a.Engine.mu.Lock()
	defer a.Engine.mu.Unlock()
	if a.peers[b.fp].Addr != "127.0.0.1" {
		t.Error("a recording moved the device")
	}
}

// A stranger holding connections open must not keep my own devices out, and nonsense on any
// input must be harmless.
func TestNonsense(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	a, b := boot(t, t.TempDir(), "A", 49071, 49072), boot(t, d, "B", 49072, 49071)
	paired(t, a, b)
	key := b.keyWith(a)
	u, _ := net.Dial("udp4", "127.0.0.1:49072")
	v, _ := net.Dial("udp4", fmt.Sprintf("127.0.0.1:%d", earPort(key, b.fp, today())))
	tcp := []string{fmt.Sprintf("127.0.0.1:%d", b.port2()), ""}
	b.PairStart()
	b.Engine.mu.Lock()
	tcp[1] = strings.Replace(b.pair.tcp.Addr().String(), "[::]", "127.0.0.1", 1)
	b.Engine.mu.Unlock()
	var wg sync.WaitGroup
	for i := 0; i < 400; i++ {
		junk := random(rand.IntN(900) + 1)
		switch i % 5 {
		case 0:
			u.Write(junk)
			v.Write(junk)
		case 1:
			u.Write(append([]byte(`{"wifihole":3,"pair":`), junk...))
		case 2:
			v.Write(seal(key, a.fp, junk))
		case 3:
			x, _ := json.Marshal(map[string]any{"t": "hello", "fp": strings.Repeat("z", i), "port": i * 1000, "time": i, "name": string(junk)})
			v.Write(seal(key, a.fp, x))
		case 4:
			wg.Add(1)
			go func() {
				defer wg.Done()
				c, err := net.Dial("tcp4", strings.Replace(tcp[i/5%2], "0.0.0.0", "127.0.0.1", 1))
				if err == nil {
					c.SetDeadline(time.Now().Add(time.Second))
					c.Read(make([]byte, 16))
					c.Write(junk)
					c.Read(junk)
					c.Close()
				}
			}()
		}
	}
	wg.Wait()
	b.PairStop()
	f := file(t, "after.bin", 3<<20)
	until(t, "still online", func() bool { return a.online(b) })
	if _, err := a.Send(b.id(), []string{f}); err != nil {
		t.Fatal(err)
	}
	until(t, "still works", func() bool { return a.last().State == "done" })
	same(t, f, filepath.Join(d, "in", "after.bin"))
}

func FuzzMessage(f *testing.F) {
	b, _ := frame(message{V: 2, Files: []fileInfo{{"a", 1, 1}}})
	f.Add(b)
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := readMsg(bytes.NewReader(b), 4096)
		if err == nil && m.News != nil {
			c := &Book{Friends: map[string]Friend{}}
			c.learn(m.News, "x", "y")
			m.News.digest()
			for _, f := range c.Friends {
				if f.sure() {
					t.Fatal("let somebody in")
				}
			}
		}
		for _, x := range m.Files {
			for _, p := range cleanPath(x.Name) {
				if p == ".." || p == "." || p == "" || strings.ContainsAny(p, "/\\:\x00") || len(p) > 200 {
					t.Fatalf("%q -> %q", x.Name, p)
				}
			}
		}
	})
}

// Record every byte between two devices, from pairing to the last file, and look for anything
// readable: names, file names, contents, keys.
func TestNothingReadableOnTheWire(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "SecretLaptop", 49081, 49082), boot(t, d[1], "SecretPhone", 49082, 49081)
	var mu sync.Mutex
	var wire bytes.Buffer
	a.Engine.mu.Lock()
	a.TestTap(writer(func(p []byte) { mu.Lock(); wire.Write(p); mu.Unlock() }))
	a.Engine.mu.Unlock()
	for _, x := range []*box{a, b} {
		x.Engine.mu.Lock()
		x.testPost = func(p []byte, _ *net.UDPAddr) { mu.Lock(); wire.Write(p); mu.Unlock() }
		x.Engine.mu.Unlock()
	}
	paired(t, a, b)
	f := filepath.Join(t.TempDir(), "SecretPlan.txt")
	os.WriteFile(f, bytes.Repeat([]byte("SecretContents "), 1<<16), 0o600)
	if _, err := a.Send(b.id(), []string{f}); err != nil {
		t.Fatal(err)
	}
	until(t, "sent", func() bool { return a.last().State == "done" && b.last().State == "done" })
	mu.Lock()
	defer mu.Unlock()
	if wire.Len() < 900000 {
		t.Fatal("recorded too little:", wire.Len())
	}
	for _, s := range []string{"Secret", a.keyWith(b), a.id(), b.id()} {
		if bytes.Contains(wire.Bytes(), []byte(s)) {
			t.Errorf("%.12q can be read on the network", s)
		}
	}
}

type writer func([]byte)

func (w writer) Write(p []byte) (int, error) { w(p); return len(p), nil }

// After everything is done, the only things on disk are the received files and the pairing.
func TestKeepsNoRecords(t *testing.T) {
	t.Parallel()
	d := []string{t.TempDir(), t.TempDir()}
	a, b := boot(t, d[0], "A", 49091, 49092), boot(t, d[1], "B", 49092, 49091)
	paired(t, a, b)
	f := file(t, "Private name.bin", 5<<20)
	a.Send(b.id(), []string{f})
	until(t, "sent", func() bool { return a.last().State == "done" && b.last().State == "done" })
	time.Sleep(300 * time.Millisecond)
	want := map[string]bool{"conf/me.pem": true, "conf/book.json": true, "conf/settings.json": true, "in/Private name.bin": true}
	for _, r := range d {
		filepath.Walk(r, func(p string, i os.FileInfo, _ error) error {
			rel, _ := filepath.Rel(r, p)
			if i.IsDir() {
				return nil
			}
			if !want[filepath.ToSlash(rel)] {
				t.Error("left on disk:", rel)
			}
			if x, _ := os.ReadFile(p); strings.HasPrefix(rel, "conf") && bytes.Contains(x, []byte("Private")) {
				t.Error("file name kept in", rel)
			}
			return nil
		})
	}
}

// Losing the private key means being a new device, which must be able to pair again.
func TestLostIdentity(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	a, b := boot(t, d, "A", 49061, 49062), boot(t, t.TempDir(), "B", 49062, 49061)
	paired(t, a, b)
	a.Close()
	os.Remove(filepath.Join(d, "conf", identityFile))
	a2 := boot(t, d, "A", 49061, 49062)
	if len(a2.Devices()) != 0 {
		t.Error("lists devices that don't know it")
	}
	paired(t, a2, b)
}

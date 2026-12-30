package core

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOnlyThisNetwork(t *testing.T) {
	nets := []*net.IPNet{{IP: net.IPv4(192, 168, 1, 20).To4(), Mask: net.CIDRMask(24, 32)}}
	for ip, want := range map[string]bool{"192.168.1.7": true, "192.168.2.7": false, "10.0.0.1": false, "8.8.8.8": false, "::1": false, "100.101.1.1": false} {
		if onLAN(net.ParseIP(ip), nets) != want {
			t.Errorf("%s: want %v", ip, want)
		}
	}
	if b := broadcastOf(nets[0]).String(); b != "192.168.1.255" {
		t.Error(b)
	}
	if n := len(sweep(nets[0])); n != 253 {
		t.Error(n)
	}
}

func TestNamesCannotEscape(t *testing.T) {
	root := t.TempDir()
	s := &saver{root: filepath.Join(root, "in"), tops: map[string]string{}}
	os.MkdirAll(s.root, 0o755)
	for _, n := range []string{"../../evil.txt", "/etc/passwd", `C:\Windows\x.dll`, `..\..\y`, "..", "", "a/../../b", "CON.txt", "x\u202Egpj.exe", "a:b", strings.Repeat("ص", 300) + ".pdf", "nul"} {
		if err := s.save(n, 2, strings.NewReader("ok"), func(int) {}); err != nil {
			t.Errorf("%q: %v", n, err)
		}
	}
	e, _ := os.ReadDir(root)
	if len(e) != 1 {
		t.Fatal("something was written outside the folder")
	}
	filepath.Walk(s.root, func(p string, i os.FileInfo, _ error) error {
		if strings.ContainsAny(i.Name(), "\u202E:") || strings.HasSuffix(i.Name(), ".part") || strings.EqualFold(i.Name(), "con.txt") {
			t.Error("bad name", p)
		}
		return nil
	})
}

func start(t *testing.T, port, other int, ev Events) *Engine {
	e, err := New(filepath.Join(t.TempDir(), "conf"), ev)
	if err != nil {
		t.Fatal(err)
	}
	e.TestMode(port, []int{other})
	e.SetFolder(filepath.Join(t.TempDir(), "in"))
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

// A device in the middle that swaps its random value after seeing ours must be dropped.
func TestCodeCannotBeSearchedFor(t *testing.T) {
	asked := make(chan bool, 5)
	e := start(t, 48801, 48802, Events{Transfer: func(Transfer) { asked <- true }})
	c, _ := loadIdentity(t.TempDir())
	conn, err := tls.Dial("tcp4", "127.0.0.1:48801", tlsConfig(c))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(random(32))
	writeMsg(conn, message{V: 1, Name: "x", Commit: hex.EncodeToString(h[:]), Files: []fileInfo{{"a", 1}}})
	if m, err := readMsg(conn, 4096); err != nil || len(m.Nonce) != 64 {
		t.Fatal(err, m)
	}
	writeMsg(conn, message{Nonce: hex.EncodeToString(random(32))})
	if _, err := readMsg(conn, 4096); err == nil {
		t.Error("connection stayed open")
	}
	select {
	case <-asked:
		t.Error("the user was asked")
	case <-time.After(200 * time.Millisecond):
	}
	_ = e
}

// Someone announcing another device's identity must not receive the file.
func TestImpostorGetsNothing(t *testing.T) {
	out := make(chan Transfer, 20)
	a := start(t, 48811, 48813, Events{Transfer: func(x Transfer) { out <- x }})
	start(t, 48813, 48811, Events{})
	a.mu.Lock()
	a.peers["f00d"] = &Peer{ID: "f00d", Name: "Mum", Addr: "127.0.0.1", Port: 48813, seen: time.Now()}
	a.mu.Unlock()
	f := filepath.Join(t.TempDir(), "s.txt")
	os.WriteFile(f, []byte("secret"), 0o600)
	if _, err := a.Send("f00d", []string{f}); err != nil {
		t.Fatal(err)
	}
	for x := range out {
		if x.Finished() {
			if x.State != "failed" || x.Done != 0 || !strings.Contains(x.Error, "different device") {
				t.Errorf("%+v", x)
			}
			return
		}
	}
}

// Connections that skip TLS or don't identify themselves are dropped.
func TestAnonymousIsRefused(t *testing.T) {
	start(t, 48821, 48822, Events{Transfer: func(Transfer) { t.Error("asked") }})
	conn, err := tls.Dial("tcp4", "127.0.0.1:48821", &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13})
	if err == nil {
		writeMsg(conn, message{V: 1, Files: []fileInfo{{"a", 1}}})
		if _, err = readMsg(conn, 4096); err == nil {
			t.Error("accepted without a certificate")
		}
	}
}

func TestCancelMidway(t *testing.T) {
	var a, b *Engine
	done := make(chan Transfer, 5)
	b = start(t, 48831, 48832, Events{Transfer: func(x Transfer) {
		if x.State == "waiting" {
			go b.Answer(x.ID, true, false)
		}
		if x.State == "active" && x.Done > 0 {
			go b.Cancel(x.ID)
		}
	}})
	a = start(t, 48832, 48831, Events{Transfer: func(x Transfer) {
		if x.Finished() {
			done <- x
		}
	}})
	for i := 0; len(a.Peers()) == 0 && i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	f := filepath.Join(t.TempDir(), "big")
	os.WriteFile(f, nil, 0o600)
	os.Truncate(f, 4<<30)
	if _, err := a.Send(b.fp, []string{f}); err != nil {
		t.Fatal(err)
	}
	if x := <-done; x.State != "failed" {
		t.Errorf("%+v", x)
	}
	time.Sleep(300 * time.Millisecond)
	if l, _ := os.ReadDir(b.Settings().Folder); len(l) != 0 {
		t.Error("left a partial file behind")
	}
}

// A device found by the wide search must stay listed even if it never hears a broadcast.
func TestStaysListedWithoutBroadcast(t *testing.T) {
	a := start(t, 48841, 48842, Events{})
	b := start(t, 48842, 48841, Events{})
	for i := 0; (len(a.Peers()) == 0 || len(b.Peers()) == 0) && i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	a.mu.Lock()
	a.testTargets = nil
	a.mu.Unlock()
	b.mu.Lock()
	b.testTargets = nil
	b.mu.Unlock()
	time.Sleep(peerTTL + 2*time.Second)
	if len(a.Peers()) != 1 || len(b.Peers()) != 1 {
		t.Error("lost each other")
	}
}

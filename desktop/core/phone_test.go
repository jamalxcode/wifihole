//go:build !windows

package core

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakePhone behaves like the Android side: files by token, passed as descriptors.
type fakePhone struct {
	root string
	mu   sync.Mutex
	n    int
	name map[string]string
	bind int
}

func (p *fakePhone) Free() int64         { return 1 << 40 }
func (p *fakePhone) Networks() string    { return "127.0.0.1/8 rubbish 10.1.2.3/33" }
func (p *fakePhone) Bind(int)            { p.mu.Lock(); p.bind++; p.mu.Unlock() }
func (p *fakePhone) tmp(t string) string { return filepath.Join(p.root, "pending-"+t) }
func (p *fakePhone) Create(path string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	t := strconv.Itoa(p.n)
	p.name[t] = path
	return t, os.WriteFile(p.tmp(t), nil, 0o600)
}
func fd(f *os.File, err error) (int, error) {
	if err != nil {
		return -1, err
	}
	defer f.Close()
	return syscall.Dup(int(f.Fd()))
}
func (p *fakePhone) Open(t string, w bool) (int, error) {
	if w {
		return fd(os.OpenFile(p.tmp(t), os.O_RDWR, 0))
	}
	return fd(os.Open(p.tmp(t)))
}
func (p *fakePhone) Commit(t string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	to := filepath.Join(p.root, "Downloads", p.name[t])
	if p.name[t] == "" {
		return errors.New("unknown")
	}
	os.MkdirAll(filepath.Dir(to), 0o755)
	return os.Rename(p.tmp(t), uniquePath(to))
}
func (p *fakePhone) Delete(t string)                  { os.Remove(p.tmp(t)) }
func (p *fakePhone) OpenSource(t string) (int, error) { return fd(os.Open(t)) }

func bootPhone(t *testing.T, name string, port int, others ...int) (*box, *fakePhone) {
	p := &fakePhone{root: t.TempDir(), name: map[string]string{}}
	b := prepare(t, filepath.Join(p.root, "app"), name, port, others...)
	b.UsePhone(p)
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	return b, p
}

func TestPhoneBothWays(t *testing.T) {
	d := t.TempDir()
	a := boot(t, d, "A", 49101, 49102)
	b, p := bootPhone(t, "Phone", 49102, 49101)
	paired(t, a, b)
	big, small := file(t, "big.bin", 200<<20), file(t, "s.txt", 9)
	a.Engine.mu.Lock()
	a.TestFlaky(30<<20, 60<<20)
	a.Engine.mu.Unlock()
	dir := filepath.Join(t.TempDir(), "Trip")
	os.MkdirAll(filepath.Join(dir, "x"), 0o755)
	os.WriteFile(filepath.Join(dir, "x", "1"), []byte("one"), 0o600)
	os.WriteFile(filepath.Join(dir, "empty"), nil, 0o600)
	if _, err := a.Send(b.id(), []string{small, dir, big}); err != nil {
		t.Fatal(err)
	}
	until(t, "phone has it", func() bool { return a.last().State == "done" && b.last().State == "done" })
	if a.last().Resumed == 0 {
		t.Error("never had to continue")
	}
	in := filepath.Join(p.root, "Downloads")
	same(t, big, filepath.Join(in, "big.bin"))
	same(t, small, filepath.Join(in, "s.txt"))
	same(t, filepath.Join(dir, "x", "1"), filepath.Join(in, "Trip", "x", "1"))
	if len(b.last().Paths) != 4 {
		t.Error("results", b.last().Paths)
	}
	st, _ := os.Stat(big)
	if _, err := b.SendPhone(a.id(), []PhoneItem{{big, "back/big.bin", st.Size(), 0}, {small, "back/s.txt", 9, 0}}); err != nil {
		t.Fatal(err)
	}
	until(t, "computer has it", func() bool { return b.last().State == "done" && b.last().Dir == "out" })
	time.Sleep(200 * time.Millisecond)
	same(t, big, filepath.Join(d, "in", "back", "big.bin"))
	left, _ := filepath.Glob(filepath.Join(p.root, "pending-*"))
	notes, _ := os.ReadDir(filepath.Join(p.root, "app", "conf", "incoming"))
	if len(left)+len(notes) != 0 {
		t.Error("left behind", left, notes)
	}
	if p.bind == 0 {
		t.Error("never tied a socket to the Wi-Fi")
	}
}

func TestPhoneStopsAndMoves(t *testing.T) {
	d := t.TempDir()
	a := boot(t, d, "A", 49111, 49112)
	b, _ := bootPhone(t, "Phone", 49112, 49111)
	paired(t, a, b)
	for i := 0; i < 3; i++ {
		b.Close()
		until(t, "gone", func() bool { return !a.online(b) })
		b.Close()
		if err := b.Start(); err != nil {
			t.Fatal(err)
		}
		b.Start()
		until(t, "back", func() bool { return a.online(b) && b.online(a) })
		go b.NetworkChanged()
		b.NetworkChanged()
	}
	f := file(t, "f", 1000)
	if _, err := b.SendPhone(a.id(), []PhoneItem{{f, "f", 1000, 0}}); err != nil {
		t.Fatal(err)
	}
	until(t, "sent", func() bool { return b.last().State == "done" })
}

// An update from version 2.0 must not cost the phone its pairing.
func TestKeepsOldPhoneIdentity(t *testing.T) {
	d := t.TempDir()
	c, err := loadIdentity(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(d, "identity.pem"))
	x, rest := pem.Decode(b)
	k, _ := pem.Decode(rest)
	if _, err := x509.ParsePKCS8PrivateKey(k.Bytes); err != nil {
		t.Fatal(err)
	}
	old := base64.StdEncoding.EncodeToString(x.Bytes) + "\n" + base64.StdEncoding.EncodeToString(k.Bytes) + "\n"
	os.Remove(filepath.Join(d, "identity.pem"))
	os.WriteFile(filepath.Join(d, "identity.txt"), []byte(old), 0o600)
	n, err := loadIdentity(d, nil)
	if err != nil || Fingerprint(n.Certificate[0]) != Fingerprint(c.Certificate[0]) {
		t.Fatal("became a different device", err)
	}
	if l, _ := os.ReadDir(d); len(l) != 1 || !strings.HasSuffix(l[0].Name(), ".pem") {
		t.Error(l)
	}
}

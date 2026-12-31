package core

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A thief copies the keys of B, adds a device of his own, and B is then removed.
func TestThiefCantBringAFriend(t *testing.T) {
	t.Parallel()
	da := t.TempDir()
	a, b := boot(t, da, "A", 49201, 49202, 49203, 49204), boot(t, t.TempDir(), "B", 49202, 49201, 49203, 49204)
	paired(t, a, b)
	x := boot(t, t.TempDir(), "X", 49203, 49201, 49202, 49204)
	paired(t, x, b)
	until(t, "A asks", func() bool { return a.asks(x) == "B" })
	// X tells A about yet another one, and that A's friend B should go. Neither may count.
	y := boot(t, t.TempDir(), "Y", 49205)
	x.Engine.mu.Lock()
	x.book.Friends[y.fp] = Friend{Name: "Y", OS: "linux", Cert: y.cert.Certificate[0]}
	x.book.Gone = append(x.book.Gone, b.fp)
	x.Engine.mu.Unlock()
	time.Sleep(12 * time.Second)
	if k := a.bookCopy(); k.sure(y.fp) || k.sure(x.fp) || !k.sure(b.fp) || len(k.Friends) != 2 {
		t.Fatal("listened to a device that nobody approved")
	}
	a.Remove(b.fp)
	if k := a.bookCopy(); len(k.Friends) != 0 {
		t.Error("the friend stayed after the device that brought it was removed")
	}
	time.Sleep(8 * time.Second)
	if len(a.Devices()) != 0 {
		t.Error("they came back", a.Devices())
	}
}

// A stolen device that is still approved says that my other one was removed. That pauses it,
// but only I can remove it, and my answer sticks.
func TestRemovalNeedsAYes(t *testing.T) {
	t.Parallel()
	a, b := boot(t, t.TempDir(), "A", 49221, 49222, 49223), boot(t, t.TempDir(), "B", 49222, 49221, 49223)
	paired(t, a, b)
	c := boot(t, t.TempDir(), "C", 49223, 49221, 49222)
	paired(t, c, a)
	until(t, "B asks", func() bool { return b.asks(c) == "A" })
	b.Approve(c.fp)
	until(t, "all three", func() bool { return b.online(c) && c.online(b) && a.online(c) && a.online(b) })
	c.Remove(a.fp)
	until(t, "B asks about A", func() bool { return b.asks(a) == "C" })
	if len(b.Devices()) != 2 {
		t.Fatal("removed without a yes")
	}
	f := file(t, "f", 1000)
	b.Send(a.id(), []string{f})
	until(t, "paused meanwhile", func() bool { return b.last().State == "failed" && strings.Contains(b.last().Error, "Approve A") })
	b.Approve(a.fp)
	time.Sleep(12 * time.Second)
	if b.asks(a) != "-" {
		t.Error("asked again")
	}
	b.Send(a.id(), []string{f})
	until(t, "works again", func() bool { return b.last().State == "done" })
}

func TestBook(t *testing.T) {
	t.Parallel()
	cert := func() ([]byte, string) {
		c, err := loadIdentity(t.TempDir(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return c.Certificate[0], Fingerprint(c.Certificate[0])
	}
	ca, a := cert()
	cb, b := cert()
	cm, me := cert()
	k := Book{Friends: map[string]Friend{a: {Name: "A", Cert: ca}}}
	n := &News{Friends: []Friend{{Name: "B", Cert: cb}, {Name: "me", Cert: cm}, {Name: "junk", Cert: []byte("junk")}, {Name: "A2", Cert: ca, Ask: true}}, Gone: []string{a, me, "zz"}}
	if !k.learn(n, a, me) || len(k.Friends) != 2 || !k.sure(a) || k.sure(b) || k.Friends[b].By != a || k.Friends[a].Name != "A" {
		t.Errorf("%+v", k.Friends)
	}
	x, err := frame(message{News: k.news()})
	if err != nil || bytes.Contains(x, []byte("ask")) || len(k.news().Friends) != 1 {
		t.Error("told others what it isn't sure of", err)
	}
	k.remove(b)
	if k.learn(n, a, me) {
		t.Error("a removed device came back by itself")
	}
	k.welcome(b, Friend{Name: "B", Cert: cb}, &News{}, me)
	if !k.sure(b) {
		t.Error("couldn't be paired again")
	}
}

type fakeVault struct{ broken bool }

func (v *fakeVault) flip(b []byte) ([]byte, error) {
	if v.broken {
		return nil, errors.New("locked")
	}
	out := make([]byte, len(b))
	for i := range b {
		out[i] = b[i] ^ 0x5a
	}
	return out, nil
}
func (v *fakeVault) Seal(b []byte) ([]byte, error) { return v.flip(b) }
func (v *fakeVault) Open(b []byte) ([]byte, error) { return v.flip(b) }

func TestKeysAreSealed(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	old, err := NewSafe(d, Events{}, nil) // an older version left them in the open
	if err != nil {
		t.Fatal(err)
	}
	c2, _ := loadIdentity(t.TempDir(), nil)
	old.book.Friends[Fingerprint(c2.Certificate[0])] = Friend{Name: "SecretOther", OS: "mac", Cert: c2.Certificate[0]}
	_ = old.saveBook()
	v := &fakeVault{}
	for i := 0; i < 2; i++ {
		e, err := NewSafe(d, Events{}, v)
		if err != nil || e.fp != old.fp || len(e.Devices()) != 1 {
			t.Fatal("lost the pairing", err)
		}
		for _, f := range []string{identityFile, "book.json"} {
			b, _ := os.ReadFile(filepath.Join(d, f))
			if !bytes.HasPrefix(b, sealed) || bytes.Contains(b, []byte("PRIVATE")) || bytes.Contains(b, []byte("SecretOther")) {
				t.Error(f, "can be read")
			}
		}
	}
	// If the system can't unlock them any more, start afresh but keep the files.
	v.broken = true
	e, err := NewSafe(d, Events{}, v)
	if err != nil || e.fp == old.fp || len(e.Devices()) != 0 {
		t.Error("used keys that it couldn't open", err)
	}
	if _, err := os.Stat(filepath.Join(d, "book.json.locked")); err != nil {
		t.Error("threw the old file away")
	}
}

func TestReceivedFilesArePrivate(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps lists instead")
	}
	da, db := t.TempDir(), t.TempDir()
	a, b := boot(t, da, "A", 49211, 49212), boot(t, db, "B", 49212, 49211)
	paired(t, a, b)
	src := filepath.Join(t.TempDir(), "Trip", "deep")
	_ = os.MkdirAll(src, 0o755)
	_ = os.WriteFile(filepath.Join(src, "p.jpg"), []byte("photo"), 0o644)
	if _, err := a.Send(b.fp, []string{filepath.Dir(src)}); err != nil {
		t.Fatal(err)
	}
	until(t, "arrives", func() bool { return b.last().State == "done" })
	n := 0
	_ = filepath.Walk(filepath.Join(db, "in", "Trip"), func(p string, i os.FileInfo, err error) error {
		n++
		if err != nil || i.Mode().Perm()&0o077 != 0 {
			t.Error(p, "is open to others", i.Mode())
		}
		return nil
	})
	if n != 3 {
		t.Error("expected 3 things, got", n)
	}
}

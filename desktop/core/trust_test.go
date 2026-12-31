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
	da := t.TempDir()
	a, b := boot(t, da, "A", 49201, 49202, 49203, 49204), boot(t, t.TempDir(), "B", 49202, 49201, 49203, 49204)
	paired(t, a, b)
	x := boot(t, t.TempDir(), "X", 49203, 49201, 49202, 49204)
	paired(t, x, b)
	until(t, "A asks", func() bool { return a.asks(x) == "B" })
	// X tells A about yet another one, which must count for nothing.
	y := strings.Repeat("ab", 32)
	x.Engine.mu.Lock()
	x.circle.Members[y] = Member{"Y", "linux", ""}
	x.Engine.mu.Unlock()
	time.Sleep(12 * time.Second)
	if c := a.circleCopy(); c.sure(y) || c.sure(x.fp) {
		t.Fatal("trusted a device that nobody approved")
	}
	a.Remove(b.fp)
	time.Sleep(2 * time.Second)
	if c := a.circleCopy(); c != nil && (c.has(x.fp) || c.has(b.fp)) {
		t.Error("the friend stayed after the device that brought it was removed")
	}
	until(t, "both are shut out", func() bool { return !a.online(x) && !a.online(b) })
	time.Sleep(6 * time.Second)
	if len(a.Devices()) != 0 {
		t.Error("they came back", a.Devices())
	}
}

func TestUnsureStaysPrivate(t *testing.T) {
	c := &Circle{Epoch: 1, Key: strings.Repeat("0", 64), Members: map[string]Member{}}
	k := strings.Repeat("c", 64)
	c.ask(k, Member{"X", "mac", ""}, "z")
	b, err := frame(message{State: c})
	if err != nil || bytes.Contains(b, []byte("nsure")) {
		t.Error("told others what it isn't sure of", err)
	}
	if c.copy().sure(k) {
		t.Error("a copy forgot the question")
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
	d := t.TempDir()
	old, err := NewSafe(d, Events{}, nil) // an older version left them in the open
	if err != nil {
		t.Fatal(err)
	}
	k := strings.Repeat("7", 64)
	old.circle = &Circle{Epoch: 1, Key: k, Members: map[string]Member{old.fp: {"Me", "mac", ""}, strings.Repeat("8", 64): {"Other", "mac", ""}}}
	_ = old.saveCircle()
	v := &fakeVault{}
	for i := 0; i < 2; i++ {
		e, err := NewSafe(d, Events{}, v)
		if err != nil || e.fp != old.fp || e.circle == nil || e.circle.Key != k || len(e.Devices()) != 1 {
			t.Fatal("lost the pairing", err)
		}
		for _, f := range []string{"identity.pem", "devices.json"} {
			b, _ := os.ReadFile(filepath.Join(d, f))
			if !bytes.HasPrefix(b, sealed) || bytes.Contains(b, []byte("PRIVATE")) || bytes.Contains(b, []byte(k)) {
				t.Error(f, "can be read")
			}
		}
	}
	// If the system can't unlock them any more, start afresh but keep the files.
	v.broken = true
	e, err := NewSafe(d, Events{}, v)
	if err != nil || e.fp == old.fp || e.circle != nil {
		t.Error("used keys that it couldn't open", err)
	}
	if _, err := os.Stat(filepath.Join(d, "devices.json.locked")); err != nil {
		t.Error("threw the old file away")
	}
}

func TestReceivedFilesArePrivate(t *testing.T) {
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

package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Removing a device, or hearing that it was removed, must also stop what is moving.
func TestRemovingStopsTransfers(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	a, b := boot(t, t.TempDir(), "A", 49301, 49302), boot(t, d, "B", 49302, 49301)
	paired(t, a, b)
	big := file(t, "big.bin", 900<<20)
	if _, err := a.Send(b.id(), []string{big}); err != nil {
		t.Fatal(err)
	}
	until(t, "moving", func() bool { return b.last().Done > 1<<20 })
	b.Remove(a.id())
	if x := b.last(); x.State != "failed" || !strings.Contains(x.Error, "no longer paired") || b.Busy() {
		t.Fatalf("%+v", x)
	}
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(d, "in", "big.bin")); err == nil {
		t.Error("it arrived anyway")
	}
	if l, _ := os.ReadDir(filepath.Join(d, "in", ".incoming")); len(l) != 0 {
		t.Error("left half a file behind")
	}
}

// Cancelled here and sent again at once: the old one must not take the new one's place away.
func TestSendAgainRightAfterCancel(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	a, b := boot(t, t.TempDir(), "A", 49311, 49312), boot(t, d, "B", 49312, 49311)
	paired(t, a, b)
	big := file(t, "big.bin", 300<<20)
	for i := 0; i < 4; i++ {
		was := b.last().Seq
		_, _ = a.Send(b.id(), []string{big})
		until(t, "moving", func() bool { x := b.last(); return x.Seq > was && x.State == "active" && x.Done > 1<<20 })
		b.Cancel(b.last().ID)
	}
	x, _ := a.Send(b.id(), []string{big})
	until(t, "done", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, n := range a.news {
			if n.ID == x && n.Finished() {
				if n.State != "done" {
					t.Fatalf("%+v", n)
				}
				return true
			}
		}
		return false
	})
	same(t, big, filepath.Join(d, "in", "big.bin"))
}

func TestSentenceInArabic(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"هاتفي didn't come back": "هاتفي didn't come back.", "élan": "Élan.", "done.": "Done."} {
		if got := sentence(errors.New(in)); got != want {
			t.Errorf("%q", got)
		}
	}
}

func TestBookEdges(t *testing.T) {
	t.Parallel()
	cert := func() ([]byte, string) {
		c, _ := loadIdentity(t.TempDir(), nil)
		return c.Certificate[0], Fingerprint(c.Certificate[0])
	}
	ca, a := cert()
	cb, b := cert()
	cx, x := cert()
	// A removes X, the answer here is to keep it. A pairs with X again, and later removes it once more.
	k := Book{Friends: map[string]Friend{a: {Name: "A", Cert: ca}, x: {Name: "X", Cert: cx}}, Kept: []string{a + "|" + x}}
	k.learn(&News{Gone: []string{x}}, a, "me")
	if !k.sure(x) {
		t.Error("asked twice about one removal")
	}
	k.learn(&News{}, a, "me")
	k.learn(&News{Gone: []string{x}}, a, "me")
	if k.sure(x) {
		t.Error("the second removal was ignored")
	}
	// A pairing with B fails at the last moment, while X was removed here.
	k = Book{Friends: map[string]Friend{a: {Name: "A", Cert: ca}, x: {Name: "X", Cert: cx}}, Gone: []string{b}}
	before := k.copy()
	k.welcome(b, Friend{Name: "B", Cert: cb}, &News{Gone: []string{a}}, "me")
	k.remove(x)
	k.undo(before, b)
	if _, back := k.Friends[x]; back || !has(k.Gone, x) || !has(k.Gone, b) || len(k.Friends) != 1 || !k.sure(a) {
		t.Errorf("%+v", k)
	}
}

// A copy of the app without its helper must not throw the keys away.
func TestMissingHelperKeepsKeys(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	e, err := NewSafe(d, Events{}, &fakeVault{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewSafe(d, Events{}, nil); err == nil {
		t.Error("started as somebody else")
	}
	if again, err := NewSafe(d, Events{}, &fakeVault{}); err != nil || again.fp != e.fp {
		t.Error("lost the keys", err)
	}
}

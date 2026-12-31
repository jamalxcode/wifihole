package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSwap(t *testing.T) {
	d := t.TempDir()
	put := func(p, s string) {
		_ = os.MkdirAll(filepath.Join(d, p), 0o755)
		_ = os.WriteFile(filepath.Join(d, p, "x"), []byte(s), 0o600)
	}
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(d, p, "x")); return string(b) }
	put("A.app", "old")
	put("new", "fresh")
	if err := swap(filepath.Join(d, "A.app"), filepath.Join(d, "new")); err != nil || read("A.app") != "fresh" {
		t.Error(err, read("A.app"))
	}
	if err := swap(filepath.Join(d, "A.app"), filepath.Join(d, "missing")); err == nil || read("A.app") != "fresh" {
		t.Error("lost the app when the new one was missing")
	}
	if l, _ := os.ReadDir(d); len(l) != 1 {
		t.Error("left something behind", l)
	}
}

func TestKeysMoveHome(t *testing.T) {
	for _, there := range []bool{false, true} {
		d := t.TempDir()
		old, now := filepath.Join(d, "roaming", "W"), filepath.Join(d, "local", "W")
		_ = os.MkdirAll(old, 0o700)
		_ = os.MkdirAll(filepath.Dir(now), 0o700)
		if there {
			_ = os.MkdirAll(filepath.Join(now, "other"), 0o700)
		}
		if settle(filepath.Join(d, "none"), now) != now {
			t.Error("a new computer should start in the new place")
		}
		for _, f := range []string{"identity.pem", "devices.json", "settings.json"} {
			_ = os.WriteFile(filepath.Join(old, f), []byte(f), 0o600)
		}
		for i := 0; i < 2; i++ {
			if settle(old, now) != now {
				t.Fatal("stayed")
			}
			for _, f := range []string{"identity.pem", "devices.json", "settings.json"} {
				if b, _ := os.ReadFile(filepath.Join(now, f)); string(b) != f {
					t.Error("lost", f)
				}
			}
		}
		if _, err := os.Stat(old); err == nil {
			t.Error("left keys in the old place")
		}
	}
}

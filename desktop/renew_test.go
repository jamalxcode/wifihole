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

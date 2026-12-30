package main

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestRightClickFiles(t *testing.T) {
	d := t.TempDir()
	x, y := filepath.Join(d, "a b.txt"), filepath.Join(d, "c")
	a := &App{}
	a.take(sendArgs([]string{"--send", x}))
	a.take(sendArgs([]string{"--send", y}))
	a.take(sendArgs([]string{"--send", x}))
	a.take(sendArgs([]string{"--login"}))
	a.take([]string{"relative.txt"})
	if !reflect.DeepEqual(a.State().Staged, []string(nil)) && len(a.staged) != 2 || len(a.staged) != 2 {
		t.Error(a.staged)
	}
}

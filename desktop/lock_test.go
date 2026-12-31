package main

import (
	"path/filepath"
	"testing"
	"time"

	"wifihole/core"
)

// Everything behind the lock must refuse, not just be covered.
func TestLocked(t *testing.T) {
	e, err := core.New(filepath.Join(t.TempDir(), "c"), core.Events{})
	if err != nil {
		t.Fatal(err)
	}
	_ = e.SetName("Secret")
	a := &App{eng: e, last: map[string]core.Transfer{"1": {ID: "1", Title: "Secret", Dir: "in", State: "done", Paths: []string{"/etc/hosts"}, Count: 1}}}
	if a.Lock() || a.shut() {
		t.Error("locked without being asked to")
	}
	_ = e.SetLock(true)
	if !a.Lock() {
		t.Fatal("didn't lock")
	}
	if s := a.State(); !s.Locked || s.Name != "" || s.Folder != "" || len(s.Devices)+len(s.Jobs) != 0 {
		t.Error("told something", s)
	}
	_, e1 := a.Paste()
	for i, err := range []error{a.Send("x", nil), a.Retry("1"), a.Approve("x"), a.Remove("x"), a.ForgetAll(), a.SetName("y"), a.Open("1"), a.SetLogin(true), a.SetLock(false), a.SetLook("", false, false), e1} {
		if err != errLocked {
			t.Error(i, err)
		}
	}
	if len(a.Inspect([]string{"/etc/hosts"}).Thumbs) != 0 || a.Inspect([]string{"/etc/hosts"}).Files != 0 || a.Thumb("1") != "" {
		t.Error("looked at files")
	}
}

// A window that is ready before the keys are must wait, not show an empty list or what is behind the lock.
func TestWindowWaitsForTheEngine(t *testing.T) {
	e, err := core.New(filepath.Join(t.TempDir(), "c"), core.Events{})
	if err != nil {
		t.Fatal(err)
	}
	_ = e.SetName("Secret")
	_ = e.SetLock(true)
	a := &App{last: map[string]core.Transfer{}, up: make(chan struct{})}
	got := make(chan State, 1)
	go func() { got <- a.State() }()
	select {
	case s := <-got:
		t.Fatal("answered too early", s)
	case <-time.After(200 * time.Millisecond):
	}
	a.eng, a.locked = e, true
	close(a.up)
	if s := <-got; !s.Locked || s.Name != "" {
		t.Error("told something", s)
	}
}

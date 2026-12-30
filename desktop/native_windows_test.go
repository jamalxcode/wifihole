package main

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestLoginAndMenu(t *testing.T) {
	exe, _ := os.Executable()
	if loginGet() {
		t.Fatal("already on")
	}
	if err := loginSet(true); err != nil || !loginGet() {
		t.Fatal(err)
	}
	if err := loginSet(false); err != nil || loginGet() {
		t.Fatal(err)
	}
	if err := menuSet(true); err != nil {
		t.Fatal(err)
	}
	for _, r := range menuRoots {
		k, err := registry.OpenKey(registry.CURRENT_USER, r+verb+`\command`, registry.QUERY_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		v, _, _ := k.GetStringValue("")
		k.Close()
		if !strings.HasPrefix(v, `"`+exe+`" --send`) {
			t.Error(v)
		}
	}
	if err := menuSet(false); err != nil {
		t.Fatal(err)
	}
	for _, r := range menuRoots {
		if _, err := registry.OpenKey(registry.CURRENT_USER, r+verb, registry.QUERY_VALUE); err == nil {
			t.Error("menu item left behind")
		}
	}
	attention() // no window: must do nothing
}

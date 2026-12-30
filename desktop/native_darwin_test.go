package main

import (
	"os"
	"strings"
	"testing"
)

func TestLogin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := loginSetFor("/private/var/folders/x/AppTranslocation/1/d/Wifihole.app/Contents/MacOS/Wifihole", true); err == nil {
		t.Error("would point at a temporary copy")
	}
	if err := loginSetFor("/Applications/My & Apps/Wifihole.app/Contents/MacOS/Wifihole", true); err != nil || !loginGet() {
		t.Fatal(err) // includes plutil's own check of the file
	}
	if b, _ := os.ReadFile(agentPath()); !strings.Contains(string(b), "<string>/Applications/My &amp; Apps/Wifihole.app</string>") {
		t.Error(string(b))
	}
	if err := loginSetFor("", false); err != nil || loginGet() {
		t.Error(err)
	}
}

package main

/*
#cgo LDFLAGS: -framework Cocoa
void wifiholeServices(void);
void wifiholeAttention(void);
void wifiholeStayAwake(int on);
*/
import "C"

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var servicesApp *App

// services lets Finder hand over files: right-click > Send with Wifihole.
func services(a *App) {
	servicesApp = a
	C.wifiholeServices()
}

//export wifiholeFiles
func wifiholeFiles(s *C.char) {
	var paths []string
	if json.Unmarshal([]byte(C.GoString(s)), &paths) == nil && servicesApp != nil {
		go func() {
			servicesApp.take(paths)
			servicesApp.front()
		}()
	}
}

// stayAwake keeps the Mac from going to sleep in the middle of a transfer.
func stayAwake(on bool) {
	n := C.int(0)
	if on {
		n = 1
	}
	C.wifiholeStayAwake(n)
}

func attention() { C.wifiholeAttention() }

func explore(string, string) {}

// menuSet has nothing to do: the menu item is declared in Info.plist and macOS shows it
// for as long as the app is in Applications.
func menuSet(bool) error { return nil }

func agentPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Library", "LaunchAgents", "company.sala.wifihole.plist")
}

func loginGet() bool {
	_, err := os.Stat(agentPath())
	return err == nil
}

func loginSet(on bool) error {
	p, err := os.Executable()
	if err != nil && on {
		return err
	}
	return loginSetFor(p, on)
}

func loginSetFor(p string, on bool) error {
	if !on {
		if err := os.Remove(agentPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	i := strings.Index(p, ".app/Contents/")
	if i < 0 || strings.Contains(p, "/AppTranslocation/") {
		return errors.New("move Wifihole to your Applications folder first, then open it from there")
	}
	app := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(p[:i+4])
	if err := os.MkdirAll(filepath.Dir(agentPath()), 0o755); err != nil {
		return err
	}
	b := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>company.sala.wifihole</string>
	<key>ProgramArguments</key>
	<array><string>/usr/bin/open</string><string>-g</string><string>-j</string><string>` + app + `</string></array>
	<key>RunAtLoad</key><true/>
</dict>
</plist>
`)
	if old, err := os.ReadFile(agentPath()); err == nil && string(old) == string(b) {
		return nil
	}
	if err := os.WriteFile(agentPath(), b, 0o644); err != nil {
		return err
	}
	return exec.Command("/usr/bin/plutil", "-lint", agentPath()).Run()
}

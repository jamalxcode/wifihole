package main

/*
#cgo LDFLAGS: -framework Cocoa -framework LocalAuthentication
void wifiholeServices(void);
void wifiholeAttention(void);
void wifiholeStayAwake(int on);
void wifiholeChime(void);
int wifiholeProve(const char *why);
char *wifiholeCopiedFiles(void);
void *wifiholeCopiedPicture(int *n);
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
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

func chime() { C.wifiholeChime() }

// clipFiles lists the files that were copied in Finder.
func clipFiles() []string {
	s := C.wifiholeCopiedFiles()
	if s == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(s))
	var l []string
	_ = json.Unmarshal([]byte(C.GoString(s)), &l)
	return l
}

// clipPicture is a copied picture or screenshot, as PNG.
func clipPicture() []byte {
	var n C.int
	p := C.wifiholeCopiedPicture(&n)
	if p == nil {
		return nil
	}
	defer C.free(p)
	return C.GoBytes(p, n)
}

func openFile(p string) error { return exec.Command("/usr/bin/open", p).Run() }

// deviceKind tells a MacBook from a desktop Mac by its battery.
func deviceKind() string {
	if b, err := exec.Command("/usr/bin/pmset", "-g", "batt").Output(); err == nil && !strings.Contains(string(b), "InternalBattery") {
		return "desktop"
	}
	return "laptop"
}

func systemLang() string {
	b, _ := exec.Command("/usr/bin/defaults", "read", "-g", "AppleLanguages").Output()
	if strings.HasPrefix(strings.TrimLeft(string(b), "( \n\t\""), "ar") {
		return "ar"
	}
	return "en"
}

// onlyHere keeps the keys out of Time Machine, so no copy ends up on another disk.
func onlyHere(dir string) {
	_ = os.MkdirAll(dir, 0o700)
	_ = exec.Command("/usr/bin/tmutil", "addexclusion", dir).Run()
}

// prove asks for Touch ID, or for the login password on a Mac without it.
func prove(why string) proof {
	s := C.CString(why)
	defer C.free(unsafe.Pointer(s))
	return proof(C.wifiholeProve(s))
}

func system() string { return "darwin" }

// install unpacks the new app, puts it where this one is, and starts it once this one has closed.
func install(zip string) error {
	p, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(zip)
	if err := exec.Command("/usr/bin/ditto", "-x", "-k", zip, dir).Run(); err != nil {
		return errors.New("the new version couldn't be unpacked")
	}
	fresh := filepath.Join(dir, "Wifihole.app")
	if err := exec.Command("/usr/bin/codesign", "--verify", "--deep", fresh).Run(); err != nil {
		return errors.New("the new version couldn't be unpacked")
	}
	byHand := func() error { _ = exec.Command("/usr/bin/open", "-R", fresh).Start(); return errPlace }
	i := strings.Index(p, ".app/Contents/")
	if i < 0 || strings.Contains(p, "/AppTranslocation/") {
		return byHand()
	}
	app := p[:i+4]
	near := filepath.Join(filepath.Dir(app), ".new-Wifihole.app") // on the same disk, so the swap is instant
	_ = os.RemoveAll(near)
	if err := exec.Command("/usr/bin/ditto", fresh, near).Run(); err != nil {
		_ = os.RemoveAll(near)
		return byHand()
	}
	if err := swap(app, near); err != nil {
		_ = os.RemoveAll(near)
		return byHand()
	}
	c := exec.Command("/bin/sh", "-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; exec /usr/bin/open "$2"`, "sh", strconv.Itoa(os.Getpid()), app)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return c.Start()
}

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

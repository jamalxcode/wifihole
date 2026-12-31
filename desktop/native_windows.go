package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	verb   = `\shell\Wifihole`
)

var menuRoots = []string{`Software\Classes\*`, `Software\Classes\Directory`}

func explore(folder, target string) {
	c := exec.Command("explorer.exe")
	line := `explorer.exe "` + folder + `"`
	if target != "" {
		line = `explorer.exe /select,"` + target + `"`
	}
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: line}
	_ = c.Start()
}

func services(*App) {}

func self() (string, error) {
	p, err := os.Executable()
	if err == nil && strings.Contains(p, `"`) {
		err = errors.New("the app's folder has an unusual name")
	}
	return p, err
}

func loginGet() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(title)
	return err == nil
}

func loginSet(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(title); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	p, err := self()
	if err != nil {
		return err
	}
	return k.SetStringValue(title, `"`+p+`" --login`)
}

// menuSet adds "Send with Wifihole" to the right-click menu of files and folders, for this
// user only. Nothing here needs an administrator.
func menuSet(on bool) error {
	p, err := self()
	if err != nil {
		return err
	}
	for _, r := range menuRoots {
		if !on {
			_ = registry.DeleteKey(registry.CURRENT_USER, r+verb+`\command`)
			_ = registry.DeleteKey(registry.CURRENT_USER, r+verb)
			continue
		}
		k, _, err := registry.CreateKey(registry.CURRENT_USER, r+verb, registry.SET_VALUE)
		if err != nil {
			return err
		}
		_ = k.SetStringValue("", "Send with Wifihole")
		_ = k.SetStringValue("Icon", `"`+p+`"`)
		_ = k.SetStringValue("MultiSelectModel", "Player")
		k.Close()
		c, _, err := registry.CreateKey(registry.CURRENT_USER, r+verb+`\command`, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = c.SetStringValue("", `"`+p+`" --send "%1"`)
		c.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

var (
	user32     = syscall.NewLazyDLL("user32.dll")
	findWindow = user32.NewProc("FindWindowW")
	flash      = user32.NewProc("FlashWindowEx")
)

var (
	awake     atomic.Bool
	awakeLoop sync.Once
	noSleep   = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
)

// stayAwake keeps the computer from going to sleep in the middle of a transfer.
func stayAwake(on bool) {
	awake.Store(on)
	awakeLoop.Do(func() {
		go func() {
			for {
				if awake.Load() {
					noSleep.Call(1) // ES_SYSTEM_REQUIRED: starts the sleep timer again
				}
				time.Sleep(20 * time.Second)
			}
		}()
	})
}

// attention flashes the taskbar button until the window is looked at.
func attention() {
	t, _ := syscall.UTF16PtrFromString(title)
	h, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(t)))
	if h == 0 {
		return
	}
	f := struct {
		size, _    uint32
		hwnd       uintptr
		flags, n   uint32
		timeout, _ uint32
	}{hwnd: h, flags: 0x2 | 0xC, n: 3}
	f.size = uint32(unsafe.Sizeof(f))
	flash.Call(uintptr(unsafe.Pointer(&f)))
}

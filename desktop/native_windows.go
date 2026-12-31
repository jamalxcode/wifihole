package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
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

var (
	shell32   = syscall.NewLazyDLL("shell32.dll")
	kernel32  = syscall.NewLazyDLL("kernel32.dll")
	execute   = shell32.NewProc("ShellExecuteW")
	dropped   = shell32.NewProc("DragQueryFileW")
	openClip  = user32.NewProc("OpenClipboard")
	closeClip = user32.NewProc("CloseClipboard")
	fromClip  = user32.NewProc("GetClipboardData")
	beep      = user32.NewProc("MessageBeep")
	power     = kernel32.NewProc("GetSystemPowerStatus")
	language  = kernel32.NewProc("GetUserDefaultUILanguage")
)

func chime() { beep.Call(0x40) }

// openFile does what a double-click does, warnings about unknown programs included.
func openFile(p string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	path, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return err
	}
	if r, _, _ := execute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(path)), 0, 0, 1); r <= 32 {
		return errors.New("no app here opens this kind of file")
	}
	return nil
}

// clipFiles lists the files that were copied in Explorer.
func clipFiles() []string {
	goruntime.LockOSThread() // the clipboard belongs to the thread that opened it
	defer goruntime.UnlockOSThread()
	if ok, _, _ := openClip.Call(0); ok == 0 {
		return nil
	}
	defer closeClip.Call()
	h, _, _ := fromClip.Call(15) // CF_HDROP
	if h == 0 {
		return nil
	}
	var l []string
	n, _, _ := dropped.Call(h, 0xFFFFFFFF, 0, 0)
	for i := uintptr(0); i < n; i++ {
		size, _, _ := dropped.Call(h, i, 0, 0)
		b := make([]uint16, size+1)
		dropped.Call(h, i, uintptr(unsafe.Pointer(&b[0])), size+1)
		l = append(l, syscall.UTF16ToString(b))
	}
	return l
}

func onlyHere(string) {} // Windows ties the keys to this computer and user

func system() string { return "windows" }

// install puts the new app where this one is, and starts it. Windows lets a running program
// be renamed, but not deleted, so the old one goes when the new one starts.
func install(file string) error {
	byHand := func() error { explore(filepath.Dir(file), file); return errPlace }
	p, err := self()
	if err != nil {
		return byHand()
	}
	near := filepath.Join(filepath.Dir(p), ".new-"+filepath.Base(p))
	if err := copyFile(file, near); err != nil {
		_ = os.Remove(near)
		return byHand()
	}
	if err := swap(p, near); err != nil {
		_ = os.Remove(near)
		return byHand()
	}
	return exec.Command(p, "--updated", strconv.Itoa(os.Getpid())).Start()
}

func copyFile(from, to string) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err = io.Copy(w, r); err == nil {
		err = w.Sync()
	}
	if e := w.Close(); err == nil {
		err = e
	}
	return err
}

func clipPicture() []byte { return nil } // the window reads those itself

// deviceKind tells a laptop from a desktop by its battery.
func deviceKind() string {
	var s [12]byte // SYSTEM_POWER_STATUS; the second byte describes the battery
	if ok, _, _ := power.Call(uintptr(unsafe.Pointer(&s[0]))); ok != 0 && s[1] != 255 && s[1]&128 == 0 {
		return "laptop"
	}
	return "desktop"
}

func systemLang() string {
	if l, _, _ := language.Call(); l&0x3FF == 1 {
		return "ar"
	}
	return "en"
}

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

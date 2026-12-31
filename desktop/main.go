// Wifihole for Mac and Windows: a window around the engine in ./core.
package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"wifihole/core"
	"wifihole/update"
)

//go:embed frontend/index.html frontend/app.js frontend/style.css frontend/icon.png frontend/worm.webp frontend/words/ar.json
var files embed.FS

type App struct {
	ctx   context.Context
	eng   *core.Engine
	fatal string
	up    chan struct{} // closed when the engine is there, or has failed

	mu     sync.Mutex
	last   map[string]core.Transfer
	staged []string // from the right-click menu, until a device is chosen
	timer  *time.Timer

	news     *update.News // what CheckUpdate found
	renewing bool

	locked bool
	asking sync.Mutex
}

func main() {
	assets, err := fs.Sub(files, "frontend")
	if err != nil {
		panic(err)
	}
	a := &App{last: map[string]core.Transfer{}, up: make(chan struct{})}
	afterUpdate(os.Args[1:])
	start := options.Normal
	if slices.Contains(os.Args[1:], "--login") {
		start = options.Minimised
	}
	a.take(sendArgs(os.Args[1:]))
	err = wails.Run(&options.App{
		Title:             title,
		Width:             400,
		Height:            540,
		MinWidth:          340,
		MinHeight:         420,
		WindowStartState:  start,
		HideWindowOnClose: goruntime.GOOS == "darwin",
		AssetServer:       &assetserver.Options{Assets: assets},
		DragAndDrop:       &options.DragAndDrop{EnableFileDrop: true},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "company.sala.wifihole",
			OnSecondInstanceLaunch: func(d options.SecondInstanceData) {
				if !slices.Contains(d.Args, "--login") {
					a.take(sendArgs(d.Args))
					a.front()
				}
			},
		},
		OnStartup:     a.start,
		OnShutdown:    func(context.Context) { a.stop() },
		OnBeforeClose: a.mayClose,
		Mac: &mac.Options{
			About:      &mac.AboutInfo{Title: title, Message: "Sends files between your own devices on the same Wi-Fi."},
			OnFileOpen: func(p string) { a.take([]string{p}); a.front() },
		},
		Bind: []interface{}{a},
	})
	if err != nil {
		panic(err)
	}
}

const title = "Wifihole"

// sendArgs reads what the right-click menu passes: --send PATH...
func sendArgs(args []string) []string {
	if i := slices.Index(args, "--send"); i >= 0 {
		return args[i+1:]
	}
	return nil
}

// take collects files from the right-click menu. Windows starts the app once per file, so
// it waits a moment for the rest before showing them.
func (a *App) take(paths []string) {
	if len(paths) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range paths {
		if filepath.IsAbs(p) && !slices.Contains(a.staged, p) {
			a.staged = append(a.staged, p)
		}
	}
	if a.timer != nil {
		a.timer.Stop()
	}
	a.timer = time.AfterFunc(400*time.Millisecond, func() {
		a.mu.Lock()
		s, ctx := append([]string{}, a.staged...), a.ctx
		a.mu.Unlock()
		if ctx != nil {
			runtime.EventsEmit(ctx, "staged", s)
		}
	})
}

func (a *App) start(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()
	up := sync.OnceFunc(func() { close(a.up) })
	defer up()
	dir, err := keyDir()
	if err == nil {
		go onlyHere(dir)
		a.eng, err = core.New(dir, core.Events{
			Devices:  func(d []core.Device) { a.emit("devices", d) },
			Notice:   func(s string) { runtime.EventsEmit(ctx, "notice", s) },
			Pair:     func(p core.PairState) { a.emit("pair", p) },
			Transfer: a.transfer,
		})
	}
	_ = os.RemoveAll(pasteDir())
	if err == nil {
		a.mu.Lock()
		a.locked = a.eng.Settings().Lock
		a.mu.Unlock()
		a.eng.SetKind(deviceKind())
		err = a.eng.Start()
	}
	if err != nil {
		a.fatal = err.Error()
		runtime.EventsEmit(ctx, "notice", a.fatal)
		return
	}
	up()
	services(a)
	_ = menuSet(!a.eng.Settings().NoMenu)
	if loginGet() {
		_ = loginSet(true) // the app may have been moved since
	}
}

// keyDir is where this device's keys and settings are: on this computer's own disk.
func keyDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil || goruntime.GOOS != "windows" {
		return filepath.Join(base, title), err
	}
	// On Windows that folder can travel to a company's server with a roaming profile. This one can't.
	local, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return settle(filepath.Join(base, title), filepath.Join(local, title)), nil
}

// settle moves the folder of an older version to its new place, and returns the one to use.
func settle(old, now string) string {
	if _, err := os.Stat(filepath.Join(now, "identity.pem")); err == nil {
		return now
	}
	if _, err := os.Stat(filepath.Join(old, "identity.pem")); err != nil {
		return now
	}
	if _, err := os.Stat(now); err == nil { // something else is there: move only our files
		if os.MkdirAll(now, 0o700) != nil {
			return old
		}
		for _, f := range []string{"settings.json", "devices.json", "identity.pem"} { // the identity last: it marks the move as done
			if err := os.Rename(filepath.Join(old, f), filepath.Join(now, f)); err != nil && !os.IsNotExist(err) {
				return old
			}
		}
		_ = os.Remove(old)
		return now
	}
	if os.Rename(old, now) != nil {
		return old
	}
	return now
}

// mayClose asks first if a transfer would be cut short.
func (a *App) mayClose(ctx context.Context) (prevent bool) {
	if a.eng == nil || !a.eng.Busy() {
		return false
	}
	quit, stay := a.say("Quit"), a.say("Keep going")
	got, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
		Type: runtime.QuestionDialog, Title: a.say("Quit Wifihole?"),
		Message: a.say("A transfer isn't finished. If you quit now it stops, and continues the next time the same files are sent."),
		Buttons: []string{quit, stay}, DefaultButton: stay, CancelButton: stay,
	})
	return err == nil && got != quit && got != "Yes" // Windows has its own button names
}

func (a *App) stop() {
	if a.eng != nil {
		a.eng.Close()
		_ = os.RemoveAll(pasteDir()) // nothing that was pasted stays behind
	}
}

func (a *App) transfer(t core.Transfer) {
	a.mu.Lock()
	if a.last[t.ID].Seq < t.Seq {
		a.last[t.ID] = t
	}
	moving := false
	for _, x := range a.last {
		moving = moving || x.State == "active" || x.State == "connecting"
	}
	a.mu.Unlock()
	stayAwake(moving)
	a.emit("transfer", t)
	if t.Dir == "in" && t.State == "done" {
		attention()
	}
}

// emit tells the window, unless it is locked. After unlocking, it asks for everything again.
func (a *App) emit(what string, v any) {
	if !a.shut() {
		runtime.EventsEmit(a.ctx, what, v)
	}
}

func (a *App) front() {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx == nil {
		return
	}
	runtime.Show(ctx)
	runtime.WindowUnminimise(ctx)
	runtime.WindowShow(ctx)
	runtime.WindowSetAlwaysOnTop(ctx, true)
	time.AfterFunc(700*time.Millisecond, func() { runtime.WindowSetAlwaysOnTop(ctx, false) })
}

type State struct {
	Devices  []core.Device   `json:"devices"`
	Name     string          `json:"name"`
	Folder   string          `json:"folder"`
	Login    bool            `json:"login"`
	Menu     bool            `json:"menu"`
	Platform string          `json:"platform"`
	Lang     string          `json:"lang"`   // the one in use
	Chosen   string          `json:"chosen"` // the one picked in Settings
	Quiet    bool            `json:"quiet"`
	Learned  bool            `json:"learned"`
	Version  string          `json:"version"`
	Lock     bool            `json:"lock"`
	Locked   bool            `json:"locked"`
	Renewed  bool            `json:"renewed"`
	Notice   string          `json:"notice"`
	Staged   []string        `json:"staged"`
	Jobs     []core.Transfer `json:"jobs"`
}

// wait is for a window that is faster than the keys. Without it, it could show an empty list, or
// what should be behind the lock.
func (a *App) wait() {
	if a.up != nil {
		select {
		case <-a.up:
		case <-time.After(20 * time.Second):
		}
	}
}

func (a *App) State() State {
	a.wait()
	s := State{Devices: []core.Device{}, Notice: a.fatal, Jobs: []core.Transfer{}, Platform: goruntime.GOOS, Lang: a.lang(), Version: update.Version}
	if a.eng == nil {
		return s
	}
	c := a.eng.Settings()
	s.Lock, s.Locked, s.Renewed = c.Lock, a.shut(), a.eng.Renewed()
	if s.Locked { // not even names
		s.Quiet = c.Quiet
		return s
	}
	s.Devices, s.Name, s.Folder, s.Menu, s.Login = a.eng.Devices(), c.Name, c.Folder, !c.NoMenu, loginGet()
	s.Chosen, s.Quiet, s.Learned = c.Lang, c.Quiet, c.Learned
	a.mu.Lock()
	s.Staged = append([]string{}, a.staged...)
	for _, t := range a.last {
		s.Jobs = append(s.Jobs, t)
	}
	a.mu.Unlock()
	slices.SortFunc(s.Jobs, func(x, y core.Transfer) int { return int(x.Seq - y.Seq) })
	return s
}

// ClearList forgets the finished transfers. The list is only ever kept in memory.
func (a *App) ClearList() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, t := range a.last {
		if t.Finished() {
			delete(a.last, id)
		}
	}
}

// ClearStaged forgets the files that came from the right-click menu.
func (a *App) ClearStaged() { a.mu.Lock(); a.staged = nil; a.mu.Unlock() }

func (a *App) ready() error {
	a.wait()
	if a.eng == nil || a.fatal != "" {
		return errors.New("Wifihole couldn't start: " + a.fatal)
	}
	if a.shut() {
		return errLocked
	}
	return nil
}

func (a *App) PickFiles() ([]string, error) {
	return runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{Title: a.say("Choose files to send")})
}

func (a *App) PickFolder() (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: a.say("Choose a folder to send")})
}

func (a *App) Send(peer string, paths []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	_, err := a.eng.Send(peer, paths)
	return err
}

func (a *App) Retry(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.eng.Retry(id)
}

func (a *App) PairStart() {
	if a.ready() == nil {
		a.eng.PairStart()
	}
}

func (a *App) PairStop() {
	if a.eng != nil {
		a.eng.PairStop()
	}
}

func (a *App) PairPick(id string) {
	if a.ready() == nil {
		a.eng.PairPick(id)
	}
}

func (a *App) PairConfirm(yes bool) {
	if a.ready() == nil {
		a.eng.PairConfirm(yes)
	}
}

func (a *App) Approve(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.eng.Approve(id)
}

func (a *App) Remove(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.eng.Remove(id)
}

func (a *App) ForgetAll() error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.eng.Leave()
}

func (a *App) SetLogin(on bool) error {
	if a.shut() {
		return errLocked
	}
	return loginSet(on)
}

func (a *App) SetMenu(on bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	if err := menuSet(on); err != nil {
		return err
	}
	return a.eng.SetMenu(on)
}

func (a *App) Cancel(id string) {
	if a.ready() == nil {
		a.eng.Cancel(id)
	}
}

func (a *App) Refresh() {
	if a.eng != nil {
		a.eng.Refresh()
	}
}

func (a *App) SetName(n string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.eng.SetName(n)
}

func (a *App) ChangeFolder() error {
	if err := a.ready(); err != nil {
		return err
	}
	d, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: a.say("Save received files in"), CanCreateDirectories: true})
	if err != nil || d == "" {
		return err
	}
	return a.eng.SetFolder(d)
}

// Show opens the folder with the received files selected. It takes a transfer's id, not a
// path, so nothing in the window can ask it to open anything else.
func (a *App) Show(id string) {
	if a.ready() != nil {
		return
	}
	a.mu.Lock()
	p := a.last[id].Paths
	a.mu.Unlock()
	folder := a.eng.Settings().Folder
	_ = os.MkdirAll(folder, 0o700)
	target := ""
	if len(p) > 0 {
		if _, err := os.Stat(p[0]); err == nil {
			target = p[0]
		}
	}
	switch goruntime.GOOS {
	case "darwin":
		if target != "" {
			_ = exec.Command("/usr/bin/open", "-R", target).Start()
		} else {
			_ = exec.Command("/usr/bin/open", folder).Start()
		}
	case "windows":
		explore(folder, target)
	}
}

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
	"sync"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"wifihole/core"
)

//go:embed frontend/index.html frontend/app.js frontend/style.css
var files embed.FS

type App struct {
	ctx   context.Context
	eng   *core.Engine
	fatal string

	mu    sync.Mutex
	last  map[string]core.Transfer
	saved map[string][]string
}

func main() {
	assets, err := fs.Sub(files, "frontend")
	if err != nil {
		panic(err)
	}
	a := &App{last: map[string]core.Transfer{}, saved: map[string][]string{}}
	err = wails.Run(&options.App{
		Title:             "Wifihole",
		Width:             460,
		Height:            700,
		MinWidth:          380,
		MinHeight:         560,
		HideWindowOnClose: goruntime.GOOS == "darwin",
		AssetServer:       &assetserver.Options{Assets: assets},
		DragAndDrop:       &options.DragAndDrop{EnableFileDrop: true},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "company.sala.wifihole",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { a.front() },
		},
		OnStartup:  a.start,
		OnShutdown: func(context.Context) { a.stop() },
		Mac:        &mac.Options{About: &mac.AboutInfo{Title: "Wifihole", Message: "Sends files to devices on the same Wi-Fi."}},
		Bind:       []interface{}{a},
	})
	if err != nil {
		panic(err)
	}
}

func (a *App) start(ctx context.Context) {
	a.ctx = ctx
	base, err := os.UserConfigDir()
	if err == nil {
		a.eng, err = core.New(filepath.Join(base, "Wifihole"), core.Events{
			Peers:    func(p []core.Peer) { runtime.EventsEmit(ctx, "peers", p) },
			Notice:   func(s string) { runtime.EventsEmit(ctx, "notice", s) },
			Transfer: a.transfer,
		})
	}
	if err == nil {
		err = a.eng.Start()
	}
	if err != nil {
		a.fatal = err.Error()
		runtime.EventsEmit(ctx, "notice", a.fatal)
	}
}

func (a *App) stop() {
	if a.eng != nil {
		a.eng.Close()
	}
}

func (a *App) transfer(t core.Transfer) {
	a.mu.Lock()
	_, known := a.last[t.ID]
	a.last[t.ID] = t
	if t.State == "done" && t.Dir == "in" {
		a.saved[t.ID] = t.Paths
	}
	a.mu.Unlock()
	runtime.EventsEmit(a.ctx, "transfer", t)
	if t.Dir == "in" && t.State == "waiting" && !known {
		a.front()
	}
}

// front brings the window up so an incoming request is seen.
func (a *App) front() {
	if a.ctx == nil {
		return
	}
	runtime.Show(a.ctx)
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
	runtime.WindowSetAlwaysOnTop(a.ctx, true)
	time.AfterFunc(700*time.Millisecond, func() { runtime.WindowSetAlwaysOnTop(a.ctx, false) })
}

type State struct {
	Peers    []core.Peer     `json:"peers"`
	Settings map[string]any  `json:"settings"`
	Notice   string          `json:"notice"`
	Pending  []core.Transfer `json:"pending"`
}

func (a *App) State() State {
	s := State{Peers: []core.Peer{}, Settings: map[string]any{}, Notice: a.fatal, Pending: []core.Transfer{}}
	if a.eng == nil {
		return s
	}
	c := a.eng.Settings()
	s.Peers = a.eng.Peers()
	s.Settings = map[string]any{"name": c.Name, "visible": c.Visible, "folder": c.Folder, "trusted": c.Trusted}
	a.mu.Lock()
	for _, t := range a.last {
		s.Pending = append(s.Pending, t)
	}
	a.mu.Unlock()
	return s
}

func (a *App) ready() error {
	if a.eng == nil || a.fatal != "" {
		return errors.New("Wifihole couldn't start: " + a.fatal)
	}
	return nil
}

func (a *App) PickFiles() ([]string, error) {
	return runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose files to send"})
}

func (a *App) PickFolder() (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose a folder to send"})
}

func (a *App) Send(peer string, paths []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	_, err := a.eng.Send(peer, paths)
	return err
}

func (a *App) Answer(id string, accept, always bool) {
	if a.eng != nil {
		a.eng.Answer(id, accept, always)
	}
}

func (a *App) Cancel(id string) {
	if a.eng != nil {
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

func (a *App) SetVisible(v bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.eng.SetVisible(v)
}

func (a *App) Untrust(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.eng.Untrust(id)
}

func (a *App) ChangeFolder() error {
	if err := a.ready(); err != nil {
		return err
	}
	d, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Save received files in", CanCreateDirectories: true})
	if err != nil || d == "" {
		return err
	}
	return a.eng.SetFolder(d)
}

// Show opens the folder with the received files selected. It takes a transfer's id, not a
// path, so nothing in the window can ask it to open anything else.
func (a *App) Show(id string) {
	if a.eng == nil {
		return
	}
	a.mu.Lock()
	p := a.saved[id]
	a.mu.Unlock()
	folder := a.eng.Settings().Folder
	_ = os.MkdirAll(folder, 0o755)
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

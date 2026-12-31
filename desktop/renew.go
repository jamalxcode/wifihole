package main

// Replacing the app with a newer one, after the person asked for it.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"wifihole/update"
)

type Found struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
}

// CheckUpdate asks GitHub for the newest version. Nothing but this button does that.
func (a *App) CheckUpdate() (*Found, error) {
	n, err := update.Check()
	a.mu.Lock()
	a.news = n
	a.mu.Unlock()
	if err != nil || n == nil {
		return nil, err
	}
	f := &Found{n.Version, n.Notes}
	if a.lang() == "ar" && n.NotesAr != "" {
		f.Notes = n.NotesAr
	}
	return f, nil
}

// InstallUpdate downloads what CheckUpdate found, puts it in place and starts it.
func (a *App) InstallUpdate() error {
	a.mu.Lock()
	n := a.news
	busy := a.renewing
	a.renewing = n != nil
	a.mu.Unlock()
	if n == nil || busy {
		return nil
	}
	defer func() { a.mu.Lock(); a.renewing = false; a.mu.Unlock() }()
	if a.eng != nil && a.eng.Busy() {
		return errBusy
	}
	dir, err := os.MkdirTemp("", "wifihole-update")
	if err != nil {
		return err
	}
	file := filepath.Join(dir, n.Files[system()].Name)
	if err := n.Download(file, func(p int) { runtime.EventsEmit(a.ctx, "update", p) }); err != nil {
		os.RemoveAll(dir)
		return err
	}
	if a.eng != nil && a.eng.Busy() { // something arrived in the meantime
		os.RemoveAll(dir)
		return errBusy
	}
	if err := install(file); err != nil {
		return err // the new app stays in its folder, which install has opened
	}
	os.RemoveAll(dir)
	runtime.Quit(a.ctx)
	return nil
}

var (
	errBusy  = errors.New("wait until the transfers have finished, then update")
	errPlace = errors.New("the app couldn't be replaced by itself. The new one is in the window that just opened. Use it instead of the old one")
)

// swap puts fresh where old is. If that fails, the old one is still there.
func swap(old, fresh string) error {
	park := parked(old)
	if err := os.RemoveAll(park); err != nil {
		return err
	}
	if err := os.Rename(old, park); err != nil {
		return err
	}
	if err := os.Rename(fresh, old); err != nil {
		_ = os.Rename(park, old)
		return err
	}
	_ = os.RemoveAll(park) // Windows can't do this while it runs; the new one does it when it starts
	return nil
}

func parked(old string) string {
	return filepath.Join(filepath.Dir(old), ".old-"+filepath.Base(old))
}

// afterUpdate waits for the old app to close: --updated PID.
func afterUpdate(args []string) {
	if i := slices.Index(args, "--updated"); i >= 0 && i+1 < len(args) {
		if pid, err := strconv.Atoi(args[i+1]); err == nil && pid > 0 {
			gone := make(chan bool, 1)
			go func() {
				if p, err := os.FindProcess(pid); err == nil {
					_, _ = p.Wait()
				}
				gone <- true
			}()
			select {
			case <-gone:
			case <-time.After(20 * time.Second):
			}
		}
		if p, err := os.Executable(); err == nil {
			_ = os.RemoveAll(parked(p))
		}
	}
}

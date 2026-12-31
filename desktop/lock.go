package main

// The optional lock. It is kept here and not only in the window, so nothing behind it can be
// reached by getting around the picture that covers it. Files still arrive while it is on.

import "errors"

var (
	errLocked = errors.New("unlock Wifihole first")
	errNoLock = errors.New("this computer has no Touch ID, Windows Hello or password set up to ask for")
)

type proof int

const (
	proofNo proof = iota
	proofYes
	proofImpossible
)

func (a *App) shut() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.locked }

// ask shows the system's own question, one at a time.
func (a *App) ask() proof {
	if !a.asking.TryLock() {
		return proofNo
	}
	defer a.asking.Unlock()
	return prove(a.say("Unlock Wifihole"))
}

// Unlock returns whether the person showed who they are.
func (a *App) Unlock() (bool, error) {
	if !a.shut() {
		return true, nil
	}
	switch a.ask() {
	case proofYes:
	case proofImpossible: // the computer's own protection was switched off, so there is nothing left to ask
		return false, errNoLock
	default:
		return false, nil
	}
	a.mu.Lock()
	a.locked = false
	a.mu.Unlock()
	return true, nil
}

// Lock is called by the window after a while without attention.
func (a *App) Lock() bool {
	if a.eng == nil || !a.eng.Settings().Lock {
		return false
	}
	a.mu.Lock()
	a.locked = true
	a.mu.Unlock()
	return true
}

// SetLock needs the same proof, in both directions.
func (a *App) SetLock(on bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	switch a.ask() {
	case proofYes:
		return a.eng.SetLock(on)
	case proofImpossible:
		return errNoLock
	}
	return nil
}

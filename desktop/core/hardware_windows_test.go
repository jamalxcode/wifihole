package core

import (
	"bytes"
	"testing"
)

// These use this PC's real protection, so they only mean something on Windows itself.
func TestHardwareWindows(t *testing.T) {
	want := []byte("a key")
	v := systemVault("")
	b, err := v.Seal(want)
	if err != nil || bytes.Contains(b, want) {
		t.Fatal("not sealed", err)
	}
	if got, err := v.Open(b); err != nil || !bytes.Equal(got, want) {
		t.Fatal("can't open its own seal", err)
	}
	if x, err := tpmSeal(want); err != nil {
		t.Log("TPM: NOT used on this PC:", err)
	} else if got, err := tpmOpen(x); err != nil || !bytes.Equal(got, want) {
		t.Error("TPM: sealed, but can't open", err)
	} else {
		t.Log("TPM: works")
	}
}

package core

import (
	"bytes"
	"os"
	"time"
)

// Vault ties the files with keys to this one device: with the Secure Enclave on a Mac, the TPM
// on Windows, and the Keystore on Android. None of them ever asks for a password.
type Vault interface {
	Seal(b []byte) ([]byte, error)
	Open(b []byte) ([]byte, error)
}

var sealed = []byte("WIFIHOLE-SEALED-1\n")

func readSecret(path string, v Vault) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(b, sealed) {
		if v != nil { // from an older version
			_ = writeSecret(path, b, v)
		}
		return b, nil
	}
	if v == nil { // this copy of the app has lost its way to the key; another one may still have it
		return nil, os.ErrPermission
	}
	err = os.ErrPermission
	for i := 0; v != nil && i < 6; i++ {
		var out []byte
		if out, err = v.Open(b[len(sealed):]); err == nil {
			return out, nil
		}
		time.Sleep(300 * time.Millisecond) // the system may still be starting
	}
	// It belongs to another computer, or the system lost its key. Pairing again is easy;
	// guessing isn't. The file is put aside, not thrown away.
	_ = os.Rename(path, path+".locked")
	return nil, err
}

func writeSecret(path string, b []byte, v Vault) error {
	if v != nil {
		if s, err := v.Seal(b); err == nil {
			// only if it can be read back
			if back, err := v.Open(s); err == nil && bytes.Equal(back, b) {
				return writeAtomic(path, append(append([]byte{}, sealed...), s...))
			}
		}
	}
	if old, err := os.ReadFile(path); err == nil && bytes.HasPrefix(old, sealed) {
		return os.ErrPermission // never go back to an open file; keep what is there
	}
	return writeAtomic(path, b)
}

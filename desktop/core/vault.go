package core

import (
	"bytes"
	"os"
	"time"
)

// Vault is what the system offers to protect keys in a file: Android's Keystore, or Windows'
// own encryption. On a Mac that would be the Keychain, which keeps asking for a password, so
// there the file is only closed to other users.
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
	return writeAtomic(path, b)
}

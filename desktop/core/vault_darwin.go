package core

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
)

// enclave uses the small helper inside the app, because Apple offers the Secure Enclave
// without the Keychain only to Swift.
type enclave struct{ tool, key string }

func systemVault(dir string) Vault {
	p, err := os.Executable()
	if err != nil {
		return nil
	}
	t := filepath.Join(filepath.Dir(p), "wifihole-enclave")
	if _, err := os.Stat(t); err != nil {
		return nil
	}
	return enclave{t, filepath.Join(dir, "enclave.key")}
}

func (v enclave) run(what string, b []byte) ([]byte, error) {
	c := exec.Command(v.tool, what, v.key)
	c.Stdin = bytes.NewReader(b)
	return c.Output()
}

func (v enclave) Seal(b []byte) ([]byte, error) { return v.run("seal", b) }
func (v enclave) Open(b []byte) ([]byte, error) { return v.run("open", b) }

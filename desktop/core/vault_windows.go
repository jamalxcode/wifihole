package core

import (
	"bytes"
	"errors"
	"os/user"
	"strings"
	"syscall"
	"unsafe"
)

var (
	crypt32   = syscall.NewLazyDLL("crypt32.dll")
	protect   = crypt32.NewProc("CryptProtectData")
	unprotect = crypt32.NewProc("CryptUnprotectData")
	advapi32  = syscall.NewLazyDLL("advapi32.dll")
	fromText  = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	setFile   = advapi32.NewProc("SetFileSecurityW")
	localFree = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

type blob struct {
	size uint32
	data *byte
}

// dpapi encrypts twice: with a key inside the computer's TPM chip, if there is one, and with a
// key that Windows derives from this user's login. A copy of the file is worthless on another
// computer or in another account.
type dpapi struct{}

func systemVault(string) Vault { return dpapi{} }

func run(p *syscall.LazyProc, b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("empty")
	}
	in, out := blob{uint32(len(b)), &b[0]}, blob{}
	// 1: never show a window
	if ok, _, err := p.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out))); ok == 0 {
		return nil, err
	}
	defer localFree.Call(uintptr(unsafe.Pointer(out.data)))
	return append([]byte{}, unsafe.Slice(out.data, out.size)...), nil
}

func (dpapi) Seal(b []byte) ([]byte, error) {
	in := append([]byte{1}, b...)
	if x, err := tpmSeal(b); err == nil {
		if back, err := tpmOpen(x); err == nil && bytes.Equal(back, b) {
			in = append([]byte{2}, x...)
		}
	}
	return run(protect, in)
}

func (dpapi) Open(b []byte) ([]byte, error) {
	x, err := run(unprotect, b)
	if err != nil || len(x) < 1 {
		return nil, errors.New("locked")
	}
	if x[0] == 2 {
		return tpmOpen(x[1:])
	}
	return x[1:], nil
}

// onlyMe closes a folder, and all that is made in it, to other accounts on this computer.
func onlyMe(dir string) {
	u, err := user.Current()
	if err != nil || !strings.HasPrefix(u.Uid, "S-1-") {
		return
	}
	text, _ := syscall.UTF16PtrFromString("D:P(A;OICI;FA;;;" + u.Uid + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	path, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return
	}
	var sd uintptr
	if ok, _, _ := fromText.Call(uintptr(unsafe.Pointer(text)), 1, uintptr(unsafe.Pointer(&sd)), 0); ok == 0 {
		return
	}
	defer localFree.Call(sd)
	setFile.Call(uintptr(unsafe.Pointer(path)), 4|0x80000000, sd) // the list of who may do what, without what comes from above
}

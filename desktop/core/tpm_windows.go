package core

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"sync"
	"syscall"
	"unsafe"
)

// The TPM holds an RSA key that can't be taken out of the chip. It wraps the AES key that
// encrypts the file.

var (
	ncrypt       = syscall.NewLazyDLL("ncrypt.dll")
	openProvider = ncrypt.NewProc("NCryptOpenStorageProvider")
	openKey      = ncrypt.NewProc("NCryptOpenKey")
	createKey    = ncrypt.NewProc("NCryptCreatePersistedKey")
	setProperty  = ncrypt.NewProc("NCryptSetProperty")
	finalizeKey  = ncrypt.NewProc("NCryptFinalizeKey")
	keyEncrypt   = ncrypt.NewProc("NCryptEncrypt")
	keyDecrypt   = ncrypt.NewProc("NCryptDecrypt")
)

const (
	quiet = 0x40 // never show a window
	pkcs1 = 2
)

var errTPM = errors.New("no TPM")

var tpmKey = sync.OnceValues(func() (uintptr, error) {
	if ncrypt.Load() != nil {
		return 0, errTPM
	}
	var prov, key uintptr
	provider, _ := syscall.UTF16PtrFromString("Microsoft Platform Crypto Provider")
	name, _ := syscall.UTF16PtrFromString("Wifihole")
	if r, _, _ := openProvider.Call(uintptr(unsafe.Pointer(&prov)), uintptr(unsafe.Pointer(provider)), 0); uint32(r) != 0 {
		return 0, errTPM
	}
	if r, _, _ := openKey.Call(prov, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(name)), 0, quiet); uint32(r) == 0 {
		return key, nil
	}
	rsa, _ := syscall.UTF16PtrFromString("RSA")
	if r, _, _ := createKey.Call(prov, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(rsa)), uintptr(unsafe.Pointer(name)), 0, 0); uint32(r) != 0 {
		return 0, errTPM
	}
	length, _ := syscall.UTF16PtrFromString("Length")
	bits := uint32(2048)
	if r, _, _ := setProperty.Call(key, uintptr(unsafe.Pointer(length)), uintptr(unsafe.Pointer(&bits)), 4, 0); uint32(r) != 0 {
		return 0, errTPM
	}
	if r, _, _ := finalizeKey.Call(key, quiet); uint32(r) != 0 {
		return 0, errTPM
	}
	return key, nil
})

func tpmDo(p *syscall.LazyProc, b []byte) ([]byte, error) {
	k, err := tpmKey()
	if err != nil || len(b) == 0 {
		return nil, errTPM
	}
	out := make([]byte, 512)
	var n uint32
	if r, _, _ := p.Call(k, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), uintptr(unsafe.Pointer(&n)), pkcs1|quiet); uint32(r) != 0 || int(n) > len(out) {
		return nil, errTPM
	}
	return out[:n], nil
}

func gcm(key []byte) cipher.AEAD {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	g, _ := cipher.NewGCM(b)
	return g
}

func tpmSeal(b []byte) ([]byte, error) {
	key := random(32)
	w, err := tpmDo(keyEncrypt, key)
	if err != nil {
		return nil, err
	}
	n := random(12)
	out := append(binary.BigEndian.AppendUint16(nil, uint16(len(w))), w...)
	return gcm(key).Seal(append(out, n...), n, b, nil), nil
}

func tpmOpen(b []byte) ([]byte, error) {
	if len(b) < 2 {
		return nil, errTPM
	}
	w := int(binary.BigEndian.Uint16(b))
	if len(b) < 2+w+12 {
		return nil, errTPM
	}
	key, err := tpmDo(keyDecrypt, b[2:2+w])
	if err != nil {
		return nil, err
	}
	g := gcm(key)
	if g == nil {
		return nil, errTPM
	}
	return g.Open(nil, b[2+w:2+w+12], b[2+w+12:], nil)
}

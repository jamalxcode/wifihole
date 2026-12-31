package main

import (
	goruntime "runtime"
	"syscall"
	"time"
	"unsafe"
)

// Windows Hello is only offered through WinRT, so this talks to it by hand.

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

var (
	// IUserConsentVerifierInterop
	iidVerifier = guid{0x39E050C3, 0x4E74, 0x441A, [8]byte{0x8D, 0xC0, 0xB8, 0x11, 0x04, 0xDF, 0x94, 0x9C}}
	// IAsyncOperation<UserConsentVerificationResult>
	iidAnswer = guid{0xFD596FFD, 0x2318, 0x558F, [8]byte{0x9D, 0xBE, 0xD2, 0x1D, 0xF4, 0x37, 0x64, 0xA5}}
	// IAsyncInfo
	iidAsync = guid{0x00000036, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}

	combase      = syscall.NewLazyDLL("combase.dll")
	roInitialize = combase.NewProc("RoInitialize")
	roFactory    = combase.NewProc("RoGetActivationFactory")
	makeString   = combase.NewProc("WindowsCreateString")
	freeString   = combase.NewProc("WindowsDeleteString")
)

// object is a COM object: its first word points to its list of functions.
type object struct{ list *[16]uintptr }

func (o *object) call(i int, args ...uintptr) bool {
	r, _, _ := syscall.SyscallN(o.list[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return int32(r) >= 0
}

func hstring(s string) uintptr {
	p, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0
	}
	var h uintptr
	makeString.Call(uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)-1), uintptr(unsafe.Pointer(&h)))
	return h
}

// prove asks for a fingerprint, a face or the PIN with Windows Hello.
func prove(why string) proof {
	if roInitialize.Find() != nil || roFactory.Find() != nil {
		return proofImpossible
	}
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	roInitialize.Call(1) // it may have been done already, which is fine
	class, text := hstring("Windows.Security.Credentials.UI.UserConsentVerifier"), hstring(why)
	defer freeString.Call(class)
	defer freeString.Call(text)
	var verifier, answer, state *object
	if r, _, _ := roFactory.Call(class, uintptr(unsafe.Pointer(&iidVerifier)), uintptr(unsafe.Pointer(&verifier))); int32(r) < 0 || verifier == nil {
		return proofImpossible
	}
	defer verifier.call(2)
	t, _ := syscall.UTF16PtrFromString(title)
	window, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(t)))
	if !verifier.call(6, window, text, uintptr(unsafe.Pointer(&iidAnswer)), uintptr(unsafe.Pointer(&answer))) || answer == nil {
		return proofImpossible
	}
	defer answer.call(2)
	if !answer.call(0, uintptr(unsafe.Pointer(&iidAsync)), uintptr(unsafe.Pointer(&state))) || state == nil {
		return proofImpossible
	}
	defer state.call(2)
	for i := 0; i < 1200; i++ { // two minutes
		var now int32
		if !state.call(7, uintptr(unsafe.Pointer(&now))) || now > 1 {
			return proofNo
		}
		if now == 1 {
			result := int32(-1)
			if !answer.call(8, uintptr(unsafe.Pointer(&result))) {
				return proofNo
			}
			switch result {
			case 0:
				return proofYes
			case 1, 2, 3: // no reader, not set up, or switched off by a company
				return proofImpossible
			}
			return proofNo
		}
		time.Sleep(100 * time.Millisecond)
	}
	return proofNo
}

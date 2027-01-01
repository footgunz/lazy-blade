//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	modKernel32      = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW = modKernel32.NewProc("CreateMutexW")
)

const errAlreadyExists = syscall.Errno(183)

func acquireSingleInstance() (func(), bool) {
	name, _ := syscall.UTF16PtrFromString(`Local\LazyBladeSingleInstance`)
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return func() {}, true
	}
	if err == errAlreadyExists {
		return func() {}, false
	}
	return func() {}, true
}

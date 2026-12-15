package pe

import (
	"syscall"
	"unsafe"
)

var moveFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")
var replaceFile = syscall.NewLazyDLL("kernel32.dll").NewProc("ReplaceFileW")

const moveFileReplaceExisting = 0x1

func replaceExisting(candidate, destination string) error {
	from, err := syscall.UTF16PtrFromString(candidate)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	ok, _, callErr := moveFileEx.Call(
		uintptr(unsafe.Pointer(from)),
		uintptr(unsafe.Pointer(to)),
		moveFileReplaceExisting,
	)
	if ok == 0 {
		return callErr
	}
	return nil
}

// replaceSelected merges metadata and named streams from the original. A backup
// is required because ReplaceFileW can move the original even when it fails.
func replaceSelected(candidate, destination, backup string) error {
	from, err := syscall.UTF16PtrFromString(candidate)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	recovery, err := syscall.UTF16PtrFromString(backup)
	if err != nil {
		return err
	}
	ok, _, callErr := replaceFile.Call(
		uintptr(unsafe.Pointer(to)),
		uintptr(unsafe.Pointer(from)),
		uintptr(unsafe.Pointer(recovery)),
		0, 0, 0,
	)
	if ok == 0 {
		return callErr
	}
	return nil
}

package pe

import (
	"fmt"
	"maps"
	"syscall"
	"unsafe"
)

var (
	findResourceEx = kernel32.NewProc("FindResourceExW")
	sizeOfResource = kernel32.NewProc("SizeofResource")
	loadResource   = kernel32.NewProc("LoadResource")
	lockResource   = kernel32.NewProc("LockResource")
)

// ReadVersionFields reads every exact RT_VERSION ID/language from an unsigned
// executable. A single editor cannot safely represent conflicting localized
// values or unsupported strings, so those files fail closed.
func ReadVersionFields(path string) (map[string]string, error) {
	if err := ValidateExecutable(path); err != nil {
		return nil, err
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	module, _, e := loadLibraryEx.Call(uintptr(unsafe.Pointer(name)), 0, 0x2)
	if module == 0 {
		return nil, fmt.Errorf("cannot inspect executable resources: %w", e)
	}
	defer freeLibrary.Call(module)
	for _, kind := range []uintptr{resourceIcon, resourceGroupIcon} {
		entries, err := resourceEntries(module, kind)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.named {
				return nil, fmt.Errorf("named resources of type %d are unsupported in merge mode", kind)
			}
		}
	}
	entries, err := resourceEntries(module, resourceVersion)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.named {
			return nil, fmt.Errorf("named version resources are unsupported in merge mode")
		}
	}
	fields := make(map[string]string)
	for i, entry := range entries {
		item, _, e := findResourceEx.Call(module, resourceVersion, uintptr(entry.id), uintptr(entry.language))
		if item == 0 {
			return nil, fmt.Errorf("cannot read version resource %d/%04x: %w", entry.id, entry.language, e)
		}
		size, _, e := sizeOfResource.Call(module, item)
		if size == 0 || size > 65535 {
			return nil, fmt.Errorf("unsupported version resource size %d: %w", size, e)
		}
		handle, _, e := loadResource.Call(module, item)
		if handle == 0 {
			return nil, fmt.Errorf("cannot load version resource: %w", e)
		}
		pointer, _, e := lockResource.Call(handle)
		if pointer == 0 {
			return nil, fmt.Errorf("cannot access version resource: %w", e)
		}
		data := unsafe.Slice((*byte)(unsafe.Pointer(pointer)), int(size))
		read, err := parseVersionFields(data, entry.language)
		if err != nil {
			return nil, fmt.Errorf("unsupported version resource %d/%04x: %w", entry.id, entry.language, err)
		}
		if i > 0 && !maps.Equal(fields, read) {
			return nil, fmt.Errorf("localized version resources have different values; editing them together is unsupported")
		}
		fields = read
	}
	return fields, nil
}

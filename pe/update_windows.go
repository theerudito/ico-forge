package pe

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	loadLibraryEx  = kernel32.NewProc("LoadLibraryExW")
	freeLibrary    = kernel32.NewProc("FreeLibrary")
	enumNames      = kernel32.NewProc("EnumResourceNamesW")
	enumLanguages  = kernel32.NewProc("EnumResourceLanguagesW")
	beginUpdate    = kernel32.NewProc("BeginUpdateResourceW")
	updateResource = kernel32.NewProc("UpdateResourceW")
	endUpdate      = kernel32.NewProc("EndUpdateResourceW")
)

const resourceIcon = 3
const resourceGroupIcon = 14
const resourceVersion = 16

type resourceEntry struct {
	id, language uint16
	name         string
	named        bool
}

func resourceEntries(module, kind uintptr) ([]resourceEntry, error) {
	var names []resourceEntry
	var invalidName bool
	callback := syscall.NewCallback(func(_, _, name, _ uintptr) uintptr {
		if name>>16 != 0 {
			chars := unsafe.Slice((*uint16)(unsafe.Pointer(name)), 32768)
			end := 0
			for end < len(chars) && chars[end] != 0 {
				end++
			}
			if end == len(chars) {
				invalidName = true
				return 0
			}
			names = append(names, resourceEntry{name: syscall.UTF16ToString(chars[:end]), named: true})
		} else {
			names = append(names, resourceEntry{id: uint16(name)})
		}
		return 1
	})
	r, _, err := enumNames.Call(module, kind, callback, 0)
	if invalidName {
		return nil, fmt.Errorf("resource type %d has an unterminated name", kind)
	}
	if r == 0 && err != syscall.Errno(1813) && err != syscall.Errno(1812) {
		return nil, fmt.Errorf("cannot inspect resource type %d: %w", kind, err)
	}
	var entries []resourceEntry
	for _, entry := range names {
		identifier, key, err := entry.identifier()
		if err != nil {
			return nil, err
		}
		var languages []uint16
		langCallback := syscall.NewCallback(func(_, _, _, lang, _ uintptr) uintptr {
			languages = append(languages, uint16(lang))
			return 1
		})
		r, _, err := enumLanguages.Call(module, kind, identifier, langCallback, 0)
		runtime.KeepAlive(key)
		if r == 0 || len(languages) == 0 {
			return nil, fmt.Errorf("cannot enumerate languages for resource %d/%s: %w", kind, entry.label(), err)
		}
		for _, language := range languages {
			entries = append(entries, resourceEntry{id: entry.id, name: entry.name, named: entry.named, language: language})
		}
	}
	return entries, nil
}

func (entry resourceEntry) label() string {
	if entry.named {
		return entry.name
	}
	return fmt.Sprint(entry.id)
}

func (entry resourceEntry) identifier() (uintptr, *uint16, error) {
	if !entry.named {
		return uintptr(entry.id), nil, nil
	}
	key, err := syscall.UTF16PtrFromString(entry.name)
	if err != nil {
		return 0, nil, err
	}
	return uintptr(unsafe.Pointer(key)), key, nil
}

func updateResources(path string, images []IconImage, fields map[string]string, replace bool) error {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	// LOAD_LIBRARY_AS_DATAFILE avoids executing the image being inspected.
	module, _, loadErr := loadLibraryEx.Call(uintptr(unsafe.Pointer(name)), 0, 0x2)
	if module == 0 {
		return fmt.Errorf("cannot inspect executable resources: %w", loadErr)
	}
	iconEntries, iconErr := resourceEntries(module, resourceIcon)
	groupEntries, groupErr := resourceEntries(module, resourceGroupIcon)
	versionEntries, versionErr := resourceEntries(module, resourceVersion)
	freeLibrary.Call(module)
	if iconErr != nil {
		return iconErr
	}
	if groupErr != nil {
		return groupErr
	}
	if versionErr != nil {
		return versionErr
	}
	oldGroupEntries, oldVersionEntries := groupEntries, versionEntries
	if !replace {
		for _, set := range [][]resourceEntry{iconEntries, groupEntries, versionEntries} {
			for _, entry := range set {
				if entry.named {
					return fmt.Errorf("named resources are unsupported in merge mode; executable was not changed")
				}
			}
		}
	}
	var maxID uint16
	if !replace {
		for _, entry := range iconEntries {
			if entry.id > maxID {
				maxID = entry.id
			}
		}
	}
	if int(maxID)+len(images) > 65535 {
		return fmt.Errorf("not enough free icon resource identifiers")
	}
	ids := make([]uint16, len(images))
	for i := range ids {
		ids[i] = maxID + uint16(i) + 1
	}
	group, err := GroupIcon(images, ids)
	if err != nil {
		return err
	}
	if len(groupEntries) == 0 {
		groupEntries = []resourceEntry{{id: 1, language: 0x0409}}
	}
	if len(versionEntries) == 0 {
		versionEntries = []resourceEntry{{id: 1, language: 0x0409}}
	}
	if replace {
		groupEntries = []resourceEntry{{id: 1, language: 0x0409}}
		versionEntries = []resourceEntry{{id: 1, language: 0x0409}}
	}
	// All localized icon groups reference new icon IDs available in their
	// respective language, not just in the English fallback.
	iconLanguages := make(map[uint16]bool)
	for _, entry := range groupEntries {
		iconLanguages[entry.language] = true
	}
	versions := make(map[uint16][]byte)
	for _, entry := range versionEntries {
		if _, ok := versions[entry.language]; !ok {
			data, err := encodeVersion(fields, entry.language)
			if err != nil {
				return err
			}
			versions[entry.language] = data
		}
	}
	handle, _, e := beginUpdate.Call(uintptr(unsafe.Pointer(name)), 0)
	if handle == 0 {
		return fmt.Errorf("cannot begin resource edit: %w", e)
	}
	committed := false
	defer func() {
		if !committed {
			endUpdate.Call(handle, 1)
		}
	}()
	write := func(kind, id, language uintptr, data []byte) error {
		r, _, e := updateResource.Call(handle, kind, id, language,
			uintptr(unsafe.Pointer(&data[0])), uintptr(uint32(len(data))))
		if r == 0 {
			return fmt.Errorf("cannot write PE resource %d/%d language %04x: %w", kind, id, language, e)
		}
		return nil
	}
	if replace {
		for _, set := range []struct {
			kind    uintptr
			entries []resourceEntry
		}{
			{resourceIcon, iconEntries}, {resourceGroupIcon, oldGroupEntries}, {resourceVersion, oldVersionEntries},
		} {
			for _, entry := range set.entries {
				id, key, err := entry.identifier()
				if err != nil {
					return err
				}
				r, _, e := updateResource.Call(handle, set.kind, id, uintptr(entry.language), 0, 0)
				runtime.KeepAlive(key)
				if r == 0 {
					return fmt.Errorf("cannot delete PE resource %d/%s language %04x: %w", set.kind, entry.label(), entry.language, e)
				}
			}
		}
	}
	for language := range iconLanguages {
		for i, image := range images {
			if err := write(resourceIcon, uintptr(ids[i]), uintptr(language), image.Data); err != nil {
				return err
			}
		}
	}
	for _, entry := range groupEntries {
		if err := write(resourceGroupIcon, uintptr(entry.id), uintptr(entry.language), group); err != nil {
			return err
		}
	}
	for _, entry := range versionEntries {
		if err := write(resourceVersion, uintptr(entry.id), uintptr(entry.language), versions[entry.language]); err != nil {
			return err
		}
	}
	r, _, e := endUpdate.Call(handle, 0)
	if r == 0 {
		return fmt.Errorf("cannot commit executable resources: %w", e)
	}
	committed = true
	return nil
}

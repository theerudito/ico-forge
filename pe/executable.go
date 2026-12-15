package pe

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func ValidateExecutable(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() < 256 {
		return fmt.Errorf("input must be a regular Windows executable")
	}
	p, err := pe.NewFile(f)
	if err != nil {
		return fmt.Errorf("invalid PE executable: %w", err)
	}
	defer p.Close()
	if p.FileHeader.Characteristics&0x0002 == 0 || p.FileHeader.Characteristics&0x2000 != 0 {
		return fmt.Errorf("input is not a Windows executable (DLLs are unsupported)")
	}
	if p.FileHeader.Machine != 0x14c && p.FileHeader.Machine != 0x8664 && p.FileHeader.Machine != 0xaa64 {
		return fmt.Errorf("unsupported PE machine type")
	}
	var dirs []pe.DataDirectory
	switch h := p.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		if h.NumberOfRvaAndSizes < 5 {
			return fmt.Errorf("missing PE certificate directory")
		}
		dirs = h.DataDirectory[:]
	case *pe.OptionalHeader64:
		if h.NumberOfRvaAndSizes < 5 {
			return fmt.Errorf("missing PE certificate directory")
		}
		dirs = h.DataDirectory[:]
	default:
		return fmt.Errorf("unsupported PE optional header")
	}
	if dirs[4].VirtualAddress != 0 || dirs[4].Size != 0 {
		return fmt.Errorf("signed executables cannot be edited: changing resources invalidates the signature")
	}
	// Windows executable resource updates require a well-formed section table.
	for _, section := range p.Sections {
		off, size := uint64(section.Offset), uint64(section.Size)
		if off > uint64(info.Size()) || size > uint64(info.Size())-off {
			return fmt.Errorf("PE section %q extends beyond the file", section.Name)
		}
	}
	// Reject a resource directory with no corresponding on-disk section.
	if dirs[2].VirtualAddress != 0 {
		found := false
		for _, s := range p.Sections {
			start, end := uint64(s.VirtualAddress), uint64(s.VirtualAddress)+uint64(max(s.VirtualSize, s.Size))
			rva := uint64(dirs[2].VirtualAddress)
			if rva >= start && rva+uint64(dirs[2].Size) <= end && rva-start+uint64(dirs[2].Size) <= uint64(s.Size) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("invalid or unsupported PE resource directory")
		}
	}
	return nil
}

func SaveCopy(source, iconPath, destination string, fields map[string]string) error {
	return SaveCopyWithRemovals(source, iconPath, destination, fields, nil)
}

// SaveCopyWithRemovals merges edits with the existing supported version fields.
// Only explicitly named removals can discard a loaded field.
func SaveCopyWithRemovals(source, iconPath, destination string, fields map[string]string, removals []string) error {
	return saveCopy(source, iconPath, destination, fields, removals, false, false)
}

// ReplaceCopy discards old icon and version resources only in an output copy.
// Unrelated resource types are preserved, and old version data is never read.
func ReplaceCopy(source, iconPath, destination string, fields map[string]string) error {
	return saveCopy(source, iconPath, destination, fields, nil, true, true)
}

// ReplaceCopyNoOverwrite replaces icon and version resources without replacing an existing output file.
func ReplaceCopyNoOverwrite(source, iconPath, destination string, fields map[string]string) error {
	return saveCopy(source, iconPath, destination, fields, nil, true, false)
}

// ReplaceInPlace prepares and validates a replacement beside the selected executable
// before replacing it. Errors before replacement leave the selected file intact.
func ReplaceInPlace(source, iconPath string, fields map[string]string) error {
	if !strings.EqualFold(filepath.Ext(source), ".exe") {
		return fmt.Errorf("input executable must have a .exe extension")
	}
	original, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !original.Mode().IsRegular() {
		return fmt.Errorf("input must be a regular file, not a directory or link")
	}
	temp, err := os.CreateTemp(filepath.Dir(source), ".ico-exe-*.exe")
	if err != nil {
		return fmt.Errorf("cannot create replacement: %w", err)
	}
	candidate := temp.Name()
	if err := temp.Close(); err != nil {
		os.Remove(candidate)
		return err
	}
	defer os.Remove(candidate)
	if err := os.Remove(candidate); err != nil {
		return err
	}
	if err := ReplaceCopyNoOverwrite(source, iconPath, candidate, fields); err != nil {
		return err
	}
	if err := os.Chmod(candidate, original.Mode().Perm()); err != nil {
		return err
	}
	current, err := os.Lstat(source)
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(original, current) ||
		original.Size() != current.Size() || !original.ModTime().Equal(current.ModTime()) {
		return fmt.Errorf("selected executable changed before replacement")
	}
	backupFile, err := os.CreateTemp(filepath.Dir(source), ".ico-exe-backup-*.exe")
	if err != nil {
		return fmt.Errorf("cannot reserve recovery file: %w", err)
	}
	backup := backupFile.Name()
	if err := backupFile.Close(); err != nil {
		os.Remove(backup)
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}
	if err := replaceSelected(candidate, source, backup); err != nil {
		if _, statErr := os.Stat(backup); statErr == nil {
			return fmt.Errorf("cannot replace selected executable: %w; original preserved at %s", err, backup)
		}
		return fmt.Errorf("cannot replace selected executable: %w", err)
	}
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("executable updated but recovery file could not be removed at %s: %w", backup, err)
	}
	return nil
}

// DestinationExists checks that a destination is distinct from the source and safe to replace.
func DestinationExists(source, destination string) (bool, error) {
	src, err := filepath.Abs(source)
	if err != nil {
		return false, err
	}
	dst, err := filepath.Abs(destination)
	if err != nil {
		return false, err
	}
	if strings.EqualFold(src, dst) {
		return false, fmt.Errorf("output must be a different file from the original executable")
	}
	sourceInfo, err := os.Stat(src)
	if err != nil {
		return false, err
	}
	if !sourceInfo.Mode().IsRegular() {
		return false, fmt.Errorf("input must be a regular file")
	}
	info, err := os.Lstat(dst)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("output must be a regular file, not a directory or link")
	}
	if os.SameFile(sourceInfo, info) {
		return false, fmt.Errorf("output must be a different file from the original executable")
	}
	return true, nil
}

func saveCopy(source, iconPath, destination string, fields map[string]string, removals []string, replace, allowOverwrite bool) error {
	if source == "" || iconPath == "" || destination == "" {
		return fmt.Errorf("choose an executable, icon, and output path")
	}
	src, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	dst, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if strings.EqualFold(src, dst) {
		return fmt.Errorf("output must be a different file from the original executable")
	}
	exists, err := DestinationExists(src, dst)
	if err != nil {
		return err
	}
	if exists && !allowOverwrite {
		return fmt.Errorf("cannot create output: existing file cannot be replaced without authorization")
	}
	var originalDestination os.FileInfo
	if exists {
		originalDestination, err = os.Lstat(dst)
		if err != nil {
			return err
		}
	}
	if !strings.EqualFold(filepath.Ext(src), ".exe") {
		return fmt.Errorf("input executable must have a .exe extension")
	}
	if !strings.EqualFold(filepath.Ext(iconPath), ".ico") {
		return fmt.Errorf("input icon must have a .ico extension")
	}
	if !strings.EqualFold(filepath.Ext(dst), ".exe") {
		return fmt.Errorf("output must have a .exe extension")
	}
	var existing map[string]string
	if replace {
		if err := ValidateExecutable(src); err != nil {
			return err
		}
		existing = make(map[string]string)
	} else {
		existing, err = ReadVersionFields(src)
		if err != nil {
			return err
		}
	}
	iconData, err := os.ReadFile(iconPath)
	if err != nil {
		return err
	}
	images, err := ParseIcon(iconData)
	if err != nil {
		return err
	}
	if _, err := EncodeVersion(fields); err != nil {
		return err
	}
	for _, name := range removals {
		allowed := false
		for _, field := range FieldNames {
			if field == name {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("invalid field removal %q", name)
		}
		if _, editing := fields[name]; editing {
			return fmt.Errorf("field %q cannot be edited and removed together", name)
		}
		delete(existing, name)
	}
	for name, value := range fields {
		existing[name] = value
	}
	if len(images) > 65535 {
		return fmt.Errorf("too many icon images")
	}
	input, err := os.Open(src)
	if err != nil {
		return err
	}
	defer input.Close()
	coff, err := readCOFFRegion(input)
	if err != nil {
		return err
	}
	var output *os.File
	if exists {
		output, err = os.CreateTemp(filepath.Dir(dst), ".ico-exe-*.exe")
	} else {
		output, err = os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	}
	if err != nil {
		return fmt.Errorf("cannot create output: %w", err)
	}
	candidate := output.Name()
	success := false
	defer func() {
		if !success {
			os.Remove(candidate)
		}
	}()
	if _, err = output.ReadFrom(input); err != nil {
		output.Close()
		return err
	}
	if err = output.Close(); err != nil {
		return err
	}
	if err = updateResources(candidate, images, existing, replace); err != nil {
		return err
	}
	if err = restoreCOFFRegion(candidate, coff); err != nil {
		return err
	}
	if err = ValidateExecutable(candidate); err != nil {
		return fmt.Errorf("output validation failed: %w", err)
	}
	if exists {
		stillExists, err := DestinationExists(src, dst)
		if err != nil || !stillExists {
			return fmt.Errorf("destination changed before replacement: %v", err)
		}
		current, err := os.Lstat(dst)
		if err != nil || !os.SameFile(originalDestination, current) {
			return fmt.Errorf("destination changed before replacement")
		}
		if err := replaceExisting(candidate, dst); err != nil {
			return fmt.Errorf("cannot replace existing output: %w", err)
		}
	}
	success = true
	return nil
}

type coffRegion struct {
	headerOffset int64
	symbols      uint32
	data         []byte
}

// Windows resource updates can move or discard the COFF region. Keep its
// original bytes because section names can refer into its string table.
func readCOFFRegion(f *os.File) (coffRegion, error) {
	var region coffRegion
	info, err := f.Stat()
	if err != nil {
		return region, err
	}
	header := make([]byte, 64)
	if _, err := f.ReadAt(header, 0); err != nil {
		return region, err
	}
	if string(header[:2]) != "MZ" {
		return region, fmt.Errorf("invalid DOS header")
	}
	peOffset := int64(binary.LittleEndian.Uint32(header[0x3c:]))
	if peOffset > info.Size()-24 {
		return region, fmt.Errorf("invalid PE header offset")
	}
	signature := make([]byte, 4)
	if _, err := f.ReadAt(signature, peOffset); err != nil {
		return region, err
	}
	if string(signature) != "PE\x00\x00" {
		return region, fmt.Errorf("invalid PE signature")
	}
	coff := make([]byte, 20)
	if _, err := f.ReadAt(coff, peOffset+4); err != nil {
		return region, err
	}
	region.headerOffset = peOffset + 12
	pointer := uint64(binary.LittleEndian.Uint32(coff[8:]))
	region.symbols = binary.LittleEndian.Uint32(coff[12:])
	if pointer == 0 {
		if region.symbols != 0 {
			return region, fmt.Errorf("COFF symbols have no table pointer")
		}
		return region, nil
	}
	size := uint64(info.Size())
	symbolBytes := uint64(region.symbols) * 18
	if pointer > size || symbolBytes > size-pointer || size-pointer-symbolBytes < 4 {
		return region, fmt.Errorf("COFF symbol or string table extends beyond the file")
	}
	stringLength := make([]byte, 4)
	if _, err := f.ReadAt(stringLength, int64(pointer+symbolBytes)); err != nil {
		return region, err
	}
	length := uint64(binary.LittleEndian.Uint32(stringLength))
	if length < 4 || length > size-pointer-symbolBytes {
		return region, fmt.Errorf("invalid COFF string table length")
	}
	total := symbolBytes + length
	if total > uint64(int(^uint(0)>>1)) {
		return region, fmt.Errorf("COFF region is too large")
	}
	region.data = make([]byte, int(total))
	if _, err := f.ReadAt(region.data, int64(pointer)); err != nil {
		return region, err
	}
	return region, nil
}

func restoreCOFFRegion(path string, region coffRegion) error {
	if region.data == nil {
		return nil
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() > int64(^uint32(0)) || int64(len(region.data)) > int64(^uint32(0))-info.Size() {
		return fmt.Errorf("COFF region exceeds PE file offset limit")
	}
	header := make([]byte, 64)
	if _, err := f.ReadAt(header, 0); err != nil {
		return err
	}
	if string(header[:2]) != "MZ" || int64(binary.LittleEndian.Uint32(header[0x3c:]))+12 != region.headerOffset {
		return fmt.Errorf("resource update changed PE header location")
	}
	signature := make([]byte, 4)
	if _, err := f.ReadAt(signature, region.headerOffset-12); err != nil {
		return err
	}
	if string(signature) != "PE\x00\x00" {
		return fmt.Errorf("resource update damaged PE signature")
	}
	if _, err := f.WriteAt(region.data, info.Size()); err != nil {
		return err
	}
	pointer := make([]byte, 8)
	binary.LittleEndian.PutUint32(pointer, uint32(info.Size()))
	binary.LittleEndian.PutUint32(pointer[4:], region.symbols)
	_, err = f.WriteAt(pointer, region.headerOffset)
	return err
}

package pe

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

type versionBlock struct {
	key      string
	kind     uint16
	value    []byte
	children []versionBlock
}

func versionText(data []byte) (string, error) {
	if len(data)%2 != 0 {
		return "", fmt.Errorf("odd-length UTF-16 string")
	}
	words := make([]uint16, len(data)/2)
	for i := range words {
		words[i] = binary.LittleEndian.Uint16(data[2*i:])
		if words[i] >= 0xd800 && words[i] <= 0xdbff {
			if i+1 >= len(words) || binary.LittleEndian.Uint16(data[2*i+2:]) < 0xdc00 ||
				binary.LittleEndian.Uint16(data[2*i+2:]) > 0xdfff {
				return "", fmt.Errorf("invalid UTF-16 surrogate pair")
			}
		} else if words[i] >= 0xdc00 && words[i] <= 0xdfff &&
			(i == 0 || words[i-1] < 0xd800 || words[i-1] > 0xdbff) {
			return "", fmt.Errorf("invalid UTF-16 surrogate pair")
		}
	}
	return string(utf16.Decode(words)), nil
}

func parseVersionBlock(data []byte) (versionBlock, error) {
	var result versionBlock
	if len(data) < 8 || int(binary.LittleEndian.Uint16(data)) != len(data) {
		return result, fmt.Errorf("invalid version block length")
	}
	result.kind = binary.LittleEndian.Uint16(data[4:])
	if result.kind > 1 {
		return result, fmt.Errorf("invalid version block type")
	}
	pos := 6
	for {
		if pos+2 > len(data) {
			return result, fmt.Errorf("unterminated version block key")
		}
		if binary.LittleEndian.Uint16(data[pos:]) == 0 {
			break
		}
		pos += 2
	}
	key, err := versionText(data[6:pos])
	if err != nil {
		return result, err
	}
	result.key = key
	pos = (pos + 2 + 3) &^ 3
	valueLength := int(binary.LittleEndian.Uint16(data[2:]))
	if result.kind == 1 {
		valueLength *= 2
	}
	if pos > len(data) || valueLength > len(data)-pos {
		return result, fmt.Errorf("version block %q has truncated value", key)
	}
	result.value = data[pos : pos+valueLength]
	pos = (pos + valueLength + 3) &^ 3
	if pos > len(data) {
		return result, fmt.Errorf("version block %q has invalid padding", key)
	}
	for pos < len(data) {
		if len(data)-pos < 2 {
			return result, fmt.Errorf("truncated child in version block %q", key)
		}
		size := int(binary.LittleEndian.Uint16(data[pos:]))
		if size < 8 || size > len(data)-pos {
			return result, fmt.Errorf("invalid child in version block %q", key)
		}
		child, err := parseVersionBlock(data[pos : pos+size])
		if err != nil {
			return result, err
		}
		result.children = append(result.children, child)
		pos += size
		pos = (pos + 3) &^ 3
	}
	if pos != len(data) {
		return result, fmt.Errorf("invalid version block alignment")
	}
	return result, nil
}

func parseVersionFields(data []byte, language uint16) (map[string]string, error) {
	root, err := parseVersionBlock(data)
	if err != nil {
		return nil, err
	}
	if root.key != "VS_VERSION_INFO" || root.kind != 0 || len(root.value) != 52 ||
		binary.LittleEndian.Uint32(root.value) != 0xFEEF04BD ||
		binary.LittleEndian.Uint32(root.value[4:]) != 0x00010000 {
		return nil, fmt.Errorf("unsupported VS_VERSION_INFO header")
	}
	fixed := root.value
	for _, check := range []struct {
		offset int
		value  uint32
	}{
		{24, 0x3f}, {28, 0}, {32, 0x40004}, {36, 1}, {40, 0}, {44, 0}, {48, 0},
	} {
		if binary.LittleEndian.Uint32(fixed[check.offset:]) != check.value {
			return nil, fmt.Errorf("unsupported fixed version attributes")
		}
	}
	fields := make(map[string]string)
	stringInfo, varInfo := false, false
	for _, child := range root.children {
		if len(child.value) != 0 {
			return nil, fmt.Errorf("unexpected data in version section %q", child.key)
		}
		switch child.key {
		case "StringFileInfo":
			if stringInfo || len(child.children) != 1 {
				return nil, fmt.Errorf("unsupported version string tables")
			}
			stringInfo = true
			table := child.children[0]
			expected := fmt.Sprintf("%04X04B0", language)
			if !strings.EqualFold(table.key, expected) || len(table.value) != 0 {
				return nil, fmt.Errorf("unsupported version string language or code page")
			}
			for _, entry := range table.children {
				allowed := false
				for _, name := range FieldNames {
					if entry.key == name {
						allowed = true
						break
					}
				}
				if !allowed || entry.kind != 1 || len(entry.children) != 0 || len(entry.value) < 2 ||
					binary.LittleEndian.Uint16(entry.value[len(entry.value)-2:]) != 0 {
					return nil, fmt.Errorf("unsupported version string %q", entry.key)
				}
				if _, duplicate := fields[entry.key]; duplicate {
					return nil, fmt.Errorf("duplicate version string %q", entry.key)
				}
				value, err := versionText(entry.value[:len(entry.value)-2])
				if err != nil || strings.ContainsRune(value, 0) {
					return nil, fmt.Errorf("invalid version string %q", entry.key)
				}
				fields[entry.key] = value
			}
		case "VarFileInfo":
			if varInfo || len(child.children) != 1 {
				return nil, fmt.Errorf("unsupported version translations")
			}
			varInfo = true
			translation := child.children[0]
			if translation.key != "Translation" || translation.kind != 0 || len(translation.value) != 4 ||
				binary.LittleEndian.Uint16(translation.value) != language ||
				binary.LittleEndian.Uint16(translation.value[2:]) != 1200 ||
				len(translation.children) != 0 {
				return nil, fmt.Errorf("unsupported version translation")
			}
		default:
			return nil, fmt.Errorf("unsupported version section %q", child.key)
		}
	}
	if !stringInfo || !varInfo {
		return nil, fmt.Errorf("version resource lacks a supported string table or translation")
	}
	for _, part := range []struct {
		name      string
		high, low int
	}{
		{"FileVersion", 8, 12}, {"ProductVersion", 16, 20},
	} {
		high, low := binary.LittleEndian.Uint32(fixed[part.high:]), binary.LittleEndian.Uint32(fixed[part.low:])
		if value, ok := fields[part.name]; ok {
			parts, err := versionParts(value)
			if err != nil ||
				parts[0] != uint16(high>>16) || parts[1] != uint16(high) ||
				parts[2] != uint16(low>>16) || parts[3] != uint16(low) {
				return nil, fmt.Errorf("%s string differs from fixed version", part.name)
			}
			continue
		}
		if high == 0 && low == 0 {
			continue
		}
		version := strconv.FormatUint(uint64(high>>16), 10) + "." +
			strconv.FormatUint(uint64(high&0xffff), 10) + "." +
			strconv.FormatUint(uint64(low>>16), 10) + "." +
			strconv.FormatUint(uint64(low&0xffff), 10)
		fields[part.name] = version
	}
	return fields, nil
}

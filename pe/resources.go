package pe

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
	"strconv"
	"strings"
	"unicode/utf16"
)

var FieldNames = []string{
	"ProductName", "FileDescription", "CompanyName", "FileVersion", "ProductVersion",
	"OriginalFilename", "InternalName", "LegalCopyright", "LegalTrademarks", "Comments",
}

type IconImage struct {
	Width, Height, Colors, Reserved byte
	Planes, BitCount                uint16
	Data                            []byte
}

func ParseIcon(data []byte) ([]IconImage, error) {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:]) != 0 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		return nil, fmt.Errorf("not a Windows .ico file")
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	if count == 0 || count > 256 || len(data) < 6+16*count {
		return nil, fmt.Errorf("invalid icon directory")
	}
	images := make([]IconImage, 0, count)
	for i := 0; i < count; i++ {
		e := data[6+i*16:]
		size, offset := uint64(binary.LittleEndian.Uint32(e[8:])), uint64(binary.LittleEndian.Uint32(e[12:]))
		if size < 24 || offset < uint64(6+16*count) || offset > uint64(len(data)) || size > uint64(len(data))-offset {
			return nil, fmt.Errorf("icon image %d has invalid bounds", i+1)
		}
		image := data[int(offset):int(offset+size)]
		width, height := uint32(e[0]), uint32(e[1])
		if width == 0 {
			width = 256
		}
		if height == 0 {
			height = 256
		}
		if bytes.HasPrefix(image, []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
			if len(image) < 33 || string(image[12:16]) != "IHDR" ||
				binary.BigEndian.Uint32(image[16:20]) != width || binary.BigEndian.Uint32(image[20:24]) != height {
				return nil, fmt.Errorf("icon image %d has invalid PNG header", i+1)
			}
			if _, err := png.Decode(bytes.NewReader(image)); err != nil {
				return nil, fmt.Errorf("icon image %d contains invalid PNG data: %w", i+1, err)
			}
		} else if len(image) < 40 || binary.LittleEndian.Uint32(image[:4]) < 40 ||
			binary.LittleEndian.Uint32(image[:4]) > uint32(len(image)) ||
			binary.LittleEndian.Uint32(image[4:8]) != width ||
			binary.LittleEndian.Uint32(image[8:12]) != 2*height {
			return nil, fmt.Errorf("icon image %d has invalid bitmap header", i+1)
		} else {
			depth := binary.LittleEndian.Uint16(image[14:16])
			compression := binary.LittleEndian.Uint32(image[16:20])
			if depth != 1 && depth != 4 && depth != 8 && depth != 24 && depth != 32 ||
				(compression != 0 && !(compression == 3 && (depth == 16 || depth == 32))) {
				return nil, fmt.Errorf("icon image %d uses unsupported bitmap encoding", i+1)
			}
			header := uint64(binary.LittleEndian.Uint32(image[:4]))
			colors := uint64(binary.LittleEndian.Uint32(image[32:36]))
			if colors == 0 && depth <= 8 {
				colors = 1 << depth
			}
			if compression == 3 && header == 40 {
				header += 12
			}
			rowBytes := ((uint64(width)*uint64(depth) + 31) / 32) * 4
			maskBytes := ((uint64(width) + 31) / 32) * 4
			required := header + colors*4 + (rowBytes+maskBytes)*uint64(height)
			if required > uint64(len(image)) {
				return nil, fmt.Errorf("icon image %d contains truncated bitmap pixels", i+1)
			}
		}
		images = append(images, IconImage{e[0], e[1], e[2], e[3],
			binary.LittleEndian.Uint16(e[4:]), binary.LittleEndian.Uint16(e[6:]),
			append([]byte(nil), image...)})
	}
	return images, nil
}

func GroupIcon(images []IconImage, ids []uint16) ([]byte, error) {
	if len(images) == 0 || len(images) != len(ids) || len(images) > 256 {
		return nil, fmt.Errorf("invalid group icon entries")
	}
	b := make([]byte, 6+14*len(images))
	binary.LittleEndian.PutUint16(b[2:], 1)
	binary.LittleEndian.PutUint16(b[4:], uint16(len(images)))
	for i, im := range images {
		e := b[6+i*14:]
		copy(e, []byte{im.Width, im.Height, im.Colors, im.Reserved})
		binary.LittleEndian.PutUint16(e[4:], im.Planes)
		binary.LittleEndian.PutUint16(e[6:], im.BitCount)
		binary.LittleEndian.PutUint32(e[8:], uint32(len(im.Data)))
		binary.LittleEndian.PutUint16(e[12:], ids[i])
	}
	return b, nil
}

func utf16Bytes(s string) string {
	runes := utf16.Encode([]rune(s + "\x00"))
	b := make([]byte, 2*len(runes))
	for i, c := range runes {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return string(b)
}

func versionParts(s string) ([4]uint16, error) {
	var result [4]uint16
	parts := strings.Split(s, ".")
	if len(parts) != 3 && len(parts) != 4 {
		return result, fmt.Errorf("version must have three or four numeric components (e.g. 1.1.1 or 1.1.1.0)")
	}
	for i, p := range parts {
		if p == "" {
			return result, fmt.Errorf("empty version component")
		}
		v, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return result, fmt.Errorf("invalid version component %q", p)
		}
		result[i] = uint16(v)
	}
	return result, nil
}

func block(key string, value []byte, valueLength, kind uint16, children ...[]byte) ([]byte, error) {
	b := make([]byte, 6)
	binary.LittleEndian.PutUint16(b[2:], valueLength)
	binary.LittleEndian.PutUint16(b[4:], kind)
	b = append(b, utf16Bytes(key)...)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	b = append(b, value...)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	for _, child := range children {
		b = append(b, child...)
	}
	if len(b) > 65535 {
		return nil, fmt.Errorf("version information exceeds 64 KiB")
	}
	binary.LittleEndian.PutUint16(b, uint16(len(b)))
	return b, nil
}

func EncodeVersion(fields map[string]string) ([]byte, error) {
	return encodeVersion(fields, 0x0409)
}

func encodeVersion(fields map[string]string, language uint16) ([]byte, error) {
	allowed := make(map[string]bool, len(FieldNames))
	for _, name := range FieldNames {
		allowed[name] = true
	}
	for name, value := range fields {
		if !allowed[name] || strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("invalid version field %q", name)
		}
		if name == "FileVersion" || name == "ProductVersion" {
			if _, err := versionParts(value); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
		}
		if len(utf16.Encode([]rune(value))) >= 65535 {
			return nil, fmt.Errorf("version field %q is too long", name)
		}
	}
	fixed := make([]byte, 52)
	put := func(off int, value uint32) { binary.LittleEndian.PutUint32(fixed[off:], value) }
	put(0, 0xFEEF04BD)
	put(4, 0x00010000)
	for _, entry := range []struct {
		name      string
		high, low int
	}{
		{"FileVersion", 8, 12}, {"ProductVersion", 16, 20},
	} {
		if text, ok := fields[entry.name]; ok {
			parts, _ := versionParts(text)
			put(entry.high, uint32(parts[0])<<16|uint32(parts[1]))
			put(entry.low, uint32(parts[2])<<16|uint32(parts[3]))
		}
	}
	put(24, 0x3F)    // file flags mask
	put(32, 0x40004) // Windows NT, 32-bit app
	put(36, 1)       // application
	var stringsData [][]byte
	for _, name := range FieldNames {
		if value, ok := fields[name]; ok {
			b, err := block(name, []byte(utf16Bytes(value)), uint16(len(utf16.Encode([]rune(value)))+1), 1)
			if err != nil {
				return nil, err
			}
			stringsData = append(stringsData, b)
		}
	}
	table, err := block(fmt.Sprintf("%04X04B0", language), nil, 0, 1, stringsData...)
	if err != nil {
		return nil, err
	}
	stringInfo, err := block("StringFileInfo", nil, 0, 1, table)
	if err != nil {
		return nil, err
	}
	translation := make([]byte, 4)
	binary.LittleEndian.PutUint16(translation, language)
	binary.LittleEndian.PutUint16(translation[2:], 1200)
	varBlock, err := block("Translation", translation, 4, 0)
	if err != nil {
		return nil, err
	}
	varInfo, err := block("VarFileInfo", nil, 0, 1, varBlock)
	if err != nil {
		return nil, err
	}
	return block("VS_VERSION_INFO", fixed, uint16(len(fixed)), 0, stringInfo, varInfo)
}

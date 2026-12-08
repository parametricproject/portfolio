package raster

import (
	"encoding/binary"
	"image"

	"golang.org/x/image/webp"
)

// Inspect the entire RIFF container, including the embedded frame header. An
// extended canvas declaration alone does not constrain decoder allocation.
func webpDecoder(b []byte) (int, image.Config, decoder, error) {
	invalid := func() (int, image.Config, decoder, error) { return 0, image.Config{}, nil, errRaster }
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" || uint64(binary.LittleEndian.Uint32(b[4:])) != uint64(len(b)-8) {
		return invalid()
	}
	a, cw, ch, w, h := 1, 0, 0, 0, 0
	var flags byte
	seen := map[string]bool{}
	for i := 12; i < len(b); {
		if len(b)-i < 8 {
			return invalid()
		}
		k := string(b[i : i+4])
		size := int64(binary.LittleEndian.Uint32(b[i+4:]))
		i += 8
		padded := size + (size & 1)
		if padded > int64(len(b)-i) {
			return invalid()
		}
		data := b[i : i+int(size)]
		if padded != size && b[i+int(size)] != 0 {
			return invalid()
		}
		i += int(padded)
		if seen[k] {
			return invalid()
		}
		seen[k] = true
		switch k {
		case "VP8X":
			if len(seen) != 1 || size != 10 || data[0]&0xc3 != 0 || data[1] != 0 || data[2] != 0 || data[3] != 0 {
				return invalid()
			}
			flags = data[0]
			cw, ch = 1+u24(data[4:]), 1+u24(data[7:])
			if !valid(cw, ch) {
				return invalid()
			}
		case "ALPH":
			if !seen["VP8X"] || flags&16 == 0 || w != 0 || size < 2 || data[0]&0xe0 != 0 || data[0]&3 > 1 {
				return invalid()
			}
		case "VP8 ":
			if w != 0 || size < 10 || data[0]&1 != 0 || string(data[3:6]) != "\x9d\x01\x2a" {
				return invalid()
			}
			w = int(binary.LittleEndian.Uint16(data[6:]) & 0x3fff)
			h = int(binary.LittleEndian.Uint16(data[8:]) & 0x3fff)
		case "VP8L":
			if w != 0 || seen["ALPH"] || size < 5 || data[0] != 0x2f {
				return invalid()
			}
			bits := binary.LittleEndian.Uint32(data[1:])
			if bits>>29 != 0 {
				return invalid()
			}
			w, h = int(bits&16383)+1, int((bits>>14)&16383)+1
		case "EXIF":
			if w == 0 || flags&8 == 0 || size > 1<<20 {
				return invalid()
			}
			var err error
			a, err = exif(data)
			if err != nil {
				return invalid()
			}
		case "ICCP", "XMP ":
			if size == 0 || size > 1<<20 || (k == "ICCP" && (flags&32 == 0 || w != 0)) || (k == "XMP " && (flags&4 == 0 || w == 0)) {
				return invalid()
			}
		case "ANIM", "ANMF":
			return invalid()
		default:
			return invalid()
		}
	}
	if !valid(w, h) || cw != 0 && (cw != w || ch != h) || flags&16 != 0 && !seen["ALPH"] && !seen["VP8L"] || flags&8 != 0 && !seen["EXIF"] || flags&32 != 0 && !seen["ICCP"] || flags&4 != 0 && !seen["XMP "] {
		return invalid()
	}
	return a, image.Config{Width: w, Height: h}, webp.Decode, nil
}
func u24(b []byte) int { return int(binary.LittleEndian.Uint16(b)) + int(b[2])<<16 }

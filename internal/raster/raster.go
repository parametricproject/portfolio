// Package raster admits a single still raster and derives a bounded display image.
package raster

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
)

const MaxEncoded = 16 << 20
const maxSide = 8192
const maxPixels = 1 << 24

var errRaster = errors.New("invalid or unsupported still image")
var slot = make(chan struct{}, 1)

type Preview struct {
	PNG           []byte
	Width, Height int
}

func valid(w, h int) bool {
	return w > 0 && h > 0 && w <= maxSide && h <= maxSide && int64(w)*int64(h) <= maxPixels
}
func exif(data []byte) (int, error) {
	data = bytes.TrimPrefix(data, []byte("Exif\x00\x00"))
	if len(data) < 8 {
		return 0, errRaster
	}
	var order binary.ByteOrder
	switch string(data[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0, errRaster
	}
	if order.Uint16(data[2:]) != 42 {
		return 0, errRaster
	}
	i := int64(order.Uint32(data[4:]))
	if i < 8 || i+2 > int64(len(data)) {
		return 0, errRaster
	}
	n := int64(order.Uint16(data[i:]))
	i += 2
	if i+n*12+4 > int64(len(data)) {
		return 0, errRaster
	}
	for j := int64(0); j < n; j++ {
		v := data[i+12*j:]
		if order.Uint16(v) == 274 {
			a := int(order.Uint16(v[8:]))
			if order.Uint16(v[2:]) != 3 || order.Uint32(v[4:]) != 1 || a < 1 || a > 8 {
				return 0, errRaster
			}
			return a, nil
		}
	}
	return 1, nil
}
func pngOrientation(b []byte) (int, error) {
	a := 1
	for i := 8; i+12 <= len(b); {
		n := int64(binary.BigEndian.Uint32(b[i:]))
		if n > int64(len(b)-i-12) {
			return 0, errRaster
		}
		data := b[i+8 : i+8+int(n)]
		kind := string(b[i+4 : i+8])
		i += int(n) + 12
		switch kind {
		case "acTL", "fcTL", "fdAT":
			return 0, errRaster
		case "eXIf":
			var err error
			a, err = exif(data)
			if err != nil {
				return 0, err
			}
		case "IEND":
			if i == len(b) && n == 0 {
				return a, nil
			}
			return 0, errRaster
		}
	}
	return 0, errRaster
}
func jpegOrientation(b []byte) (int, error) {
	a := 1
	inScan := false
	for i := 2; i < len(b); {
		if inScan {
			next := bytes.IndexByte(b[i:], 255)
			if next < 0 {
				return 0, errRaster
			}
			i += next
		}
		if b[i] != 255 {
			return 0, errRaster
		}
		for i < len(b) && b[i] == 255 {
			i++
		}
		if i >= len(b) {
			break
		}
		tag := b[i]
		i++
		if inScan && (tag == 0 || tag >= 0xd0 && tag <= 0xd7) {
			continue
		}
		inScan = false
		if tag == 0xd9 {
			if i == len(b) {
				return a, nil
			}
			break
		}
		if tag == 0xd8 || i+2 > len(b) {
			break
		}
		n := int(binary.BigEndian.Uint16(b[i:]))
		if n < 2 || n > len(b)-i {
			break
		}
		if tag == 0xe1 && bytes.HasPrefix(b[i+2:i+n], []byte("Exif\x00\x00")) {
			var err error
			a, err = exif(b[i+2 : i+n])
			if err != nil {
				return 0, err
			}
		}
		if tag == 0xda {
			inScan = true
		}
		i += n
	}
	return 0, errRaster
}

type decoder func(io.Reader) (image.Image, error)

// Stop stale work between reads, including reads by the raster decoder.
type decodeReader struct {
	ctx    context.Context
	source io.Reader
}

func (r decodeReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(p)
}

func Decode(ctx context.Context, r io.Reader) (Preview, error) {
	var p Preview
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-ctx.Done():
		return p, ctx.Err()
	}
	data, err := io.ReadAll(io.LimitReader(decodeReader{ctx, r}, MaxEncoded+1))
	if err != nil {
		return p, err
	}
	if len(data) > MaxEncoded || len(data) < 12 {
		return p, errRaster
	}
	var config image.Config
	var decode decoder
	var a int
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		a, err = pngOrientation(data)
		if err == nil {
			config, err = png.DecodeConfig(bytes.NewReader(data))
		}
		decode = png.Decode
	case data[0] == 255 && data[1] == 216:
		a, err = jpegOrientation(data)
		if err == nil {
			config, err = jpeg.DecodeConfig(bytes.NewReader(data))
		}
		decode = jpeg.Decode
	default:
		a, config, decode, err = webpDecoder(data)
	}
	if err != nil || !valid(config.Width, config.Height) {
		return p, errRaster
	}
	if err = ctx.Err(); err != nil {
		return p, err
	}
	src, err := decode(decodeReader{ctx, bytes.NewReader(data)})
	if ctx.Err() != nil {
		return p, ctx.Err()
	}
	if err != nil || src.Bounds().Dx() != config.Width || src.Bounds().Dy() != config.Height {
		return p, errRaster
	}
	w, h := config.Width, config.Height
	ow, oh := w, h
	if a >= 5 {
		ow, oh = h, w
	}
	const maxPreview = 1024
	pw, ph := ow, oh
	if max(ow, oh) > maxPreview {
		pw = max(1, ow*maxPreview/max(ow, oh))
		ph = max(1, oh*maxPreview/max(ow, oh))
	}
	dst := image.NewNRGBA(image.Rect(0, 0, pw, ph))
	for y := 0; y < ph; y++ {
		if err = ctx.Err(); err != nil {
			return p, err
		}
		for x := 0; x < pw; x++ {
			sx, sy := x*ow/pw, y*oh/ph
			if a >= 5 {
				sx, sy = sy, sx
			}
			if a == 2 || a == 3 || a == 7 || a == 8 {
				sx = w - 1 - sx
			}
			if a == 3 || a == 4 || a == 6 || a == 7 {
				sy = h - 1 - sy
			}
			switch view := src.(type) {
			case *image.NRGBA:
				dst.SetNRGBA(x, y, view.NRGBAAt(sx, sy))
			case *image.YCbCr:
				v := view.YCbCrAt(sx, sy)
				r, g, b := color.YCbCrToRGB(v.Y, v.Cb, v.Cr)
				dst.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
			default:
				dst.Set(x, y, src.At(sx, sy))
			}
		}
	}
	var out bytes.Buffer
	if err = png.Encode(&out, dst); err != nil {
		return p, err
	}
	return Preview{out.Bytes(), ow, oh}, nil
}

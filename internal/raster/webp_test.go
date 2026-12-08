package raster

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"testing"
)

func TestStillWebP(t *testing.T) {
	for _, test := range []struct {
		name          string
		width, height int
	}{
		{"still-lossy", 13, 7}, {"alpha-lossless", 13, 7}, {"oriented-alpha", 7, 13},
	} {
		t.Run(test.name, func(t *testing.T) {
			b, err := os.ReadFile("testdata/" + test.name + ".webp")
			if err != nil {
				t.Fatal(err)
			}
			p, err := Decode(context.Background(), bytes.NewReader(b))
			if err != nil || p.Width != test.width || p.Height != test.height {
				t.Fatalf("preview %dx%d, %v", p.Width, p.Height, err)
			}
			if _, err = Decode(context.Background(), bytes.NewReader(b[:len(b)-1])); err == nil {
				t.Fatal("accepted truncated file")
			}
		})
	}
}

func TestWebPFrameAdmission(t *testing.T) {
	data, err := os.ReadFile("testdata/oriented-alpha.webp")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func([]byte)
	}{
		{"animation", func(b []byte) { b[20] |= 2 }},
		{"axis", func(b []byte) { b[24] = 0; b[25] = 32 }},
		{"pixel-count", func(b []byte) { copy(b[24:30], []byte{0, 16, 0, 0, 16, 0}) }},
		{"frame-disagrees", func(b []byte) { b[24]++ }},
		{"duplicate-chunk", func(b []byte) { i := bytes.Index(b, []byte("EXIF")); copy(b[i:], "VP8 ") }},
		{"bad-frame-signature", func(b []byte) { i := bytes.Index(b, []byte("VP8 ")); b[i+11] = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := bytes.Clone(data)
			tc.change(b)
			if _, err := Decode(context.Background(), bytes.NewReader(b)); err == nil {
				t.Fatal("accepted invalid WebP")
			}
		})
	}
	// A complete and correctly sized container still needs a decodable raster.
	damaged := []byte("RIFF\x12\x00\x00\x00WEBPVP8L\x05\x00\x00\x00\x2f\x00\x00\x00\x00\x00")
	binary.LittleEndian.PutUint32(damaged[4:], uint32(len(damaged)-8))
	if _, err := Decode(context.Background(), bytes.NewReader(damaged)); err == nil {
		t.Fatal("accepted missing raster")
	}
}

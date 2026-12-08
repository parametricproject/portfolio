package raster

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func chunk(kind string, body []byte) []byte {
	b := make([]byte, len(body)+12)
	binary.BigEndian.PutUint32(b, uint32(len(body)))
	copy(b[4:8], kind)
	copy(b[8:], body)
	binary.BigEndian.PutUint32(b[len(b)-4:], crc32.ChecksumIEEE(b[4:len(b)-4]))
	return b
}
func TestStillAdmission(t *testing.T) {
	ctx := context.Background()
	src := image.NewNRGBA(image.Rect(0, 0, 12, 7))
	src.Set(5, 3, color.NRGBA{R: 255, A: 150})
	var p, j bytes.Buffer
	if err := png.Encode(&p, src); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&j, src, nil); err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{p.Bytes(), j.Bytes()} {
		got, err := Decode(ctx, bytes.NewReader(b))
		if err != nil || got.Width != 12 || got.Height != 7 {
			t.Fatal(got, err)
		}
	}
	// TIFF IFD0 orientation 6, rotate source clockwise before crop.
	ex := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	insert := func(body []byte) []byte { return bytes.Join([][]byte{p.Bytes()[:33], body, p.Bytes()[33:]}, nil) }
	rot, err := Decode(ctx, bytes.NewReader(insert(chunk("eXIf", ex))))
	if err != nil || rot.Width != 7 || rot.Height != 12 {
		t.Fatal(rot, err)
	}
	header := append([]byte{}, p.Bytes()[16:29]...)
	binary.BigEndian.PutUint32(header, 8193)
	huge := bytes.Join([][]byte{p.Bytes()[:8], chunk("IHDR", header), p.Bytes()[33:]}, nil)
	bad := [][]byte{huge, insert(chunk("acTL", make([]byte, 8))), insert(chunk("eXIf", []byte("bad"))), p.Bytes()[:p.Len()-1], j.Bytes()[:j.Len()-2], []byte("unknown")}
	for i, b := range bad {
		if _, err := Decode(ctx, bytes.NewReader(b)); err == nil {
			t.Fatal("invalid input accepted", i)
		}
	}
	if valid(5000, 5000) || !valid(4096, 4096) || valid(8193, 1) {
		t.Fatal("independent limits")
	}
}

// Full admission, oriented resampling and bounded PNG encoding. The archive
// benchmark separately measures the cost of moving original opaque bytes.
func BenchmarkRasterPreview(b *testing.B) {
	var photo bytes.Buffer
	src := image.NewRGBA(image.Rect(0, 0, 4032, 3024))
	// Synthetic bands provide a redistributable camera-sized input.
	for y := 0; y < src.Bounds().Dy(); y++ {
		for x := 0; x < src.Bounds().Dx(); x++ {
			src.SetRGBA(x, y, color.RGBA{uint8(x / 3), uint8(y / 5), uint8(x ^ y), 255})
		}
	}
	if err := jpeg.Encode(&photo, src, &jpeg.Options{Quality: 90}); err != nil {
		b.Fatal(err)
	}
	alpha := image.NewNRGBA(image.Rect(0, 0, 4096, 4096))
	for y := 0; y < 4096; y++ {
		for x := 0; x < 4096; x++ {
			i := alpha.PixOffset(x, y)
			alpha.Pix[i] = uint8(x)
			alpha.Pix[i+1] = uint8(y)
			alpha.Pix[i+3] = uint8(x ^ y)
		}
	}
	var p bytes.Buffer
	if err := png.Encode(&p, alpha); err != nil {
		b.Fatal(err)
	}
	for _, c := range []struct {
		name string
		data []byte
	}{{"12MP-JPEG", photo.Bytes()}, {"16MP-alpha-PNG", p.Bytes()}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(c.data)))
			for b.Loop() {
				if _, err := Decode(context.Background(), bytes.NewReader(c.data)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

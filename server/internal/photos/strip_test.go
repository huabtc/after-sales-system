package photos

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func picture() image.Image {
	m := image.NewRGBA(image.Rect(0, 0, 64, 40))
	for i := range 64 * 40 {
		m.Set(i%64, i/64, color.RGBA{uint8(i), uint8(i * 7), uint8(i / 9), 255})
	}
	return m
}

func segment(marker byte, payload string) []byte {
	b := binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(payload)+2))
	return append(b, payload...)
}

func TestStripJPEG(t *testing.T) {
	var clean bytes.Buffer
	jpeg.Encode(&clean, picture(), nil)
	exif := "Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00GPS-SECRET"
	in := append([]byte{0xFF, 0xD8}, segment(0xE1, exif)...)
	in = append(in, segment(0xE1, "http://ns.adobe.com/xap/1.0/\x00GPS-SECRET")...)
	in = append(in, segment(0xE2, "MPF\x00GPS-SECRET")...)
	in = append(in, segment(0xE2, "ICC_PROFILE\x00profile")...)
	in = append(in, segment(0xFE, "GPS-SECRET")...)
	in = append(in, clean.Bytes()[2:]...)
	in = append(in, "GPS-SECRET second image"...)

	out, err := StripMetadata(in, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("SECRET")) {
		t.Error("metadata left in the file")
	}
	if !bytes.Contains(out, []byte("ICC_PROFILE")) {
		t.Error("colour profile lost")
	}
	if got := exifRotation(out[6:]); got != 6 {
		t.Errorf("rotation = %d, want 6", got)
	}
	a, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := jpeg.Decode(bytes.NewReader(clean.Bytes()))
	if a.At(33, 21) != b.At(33, 21) || a.Bounds() != b.Bounds() {
		t.Error("picture changed")
	}
	for n := range out[:len(out)-2] {
		StripMetadata(in[:n], "image/jpeg") // must not panic on a cut file
	}
}

func TestStripPNG(t *testing.T) {
	var clean bytes.Buffer
	png.Encode(&clean, picture())
	c := clean.Bytes()
	text := []byte("tEXtLocation\x00GPS-SECRET")
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(text)-4))
	chunk = append(chunk, text...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(text))
	in := append(append(append([]byte{}, c[:33]...), chunk...), c[33:]...)
	out, err := StripMetadata(append(in, "SECRET"...), "image/png")
	if err != nil || !bytes.Equal(out, c) {
		t.Errorf("want the clean file back, err %v", err)
	}
}

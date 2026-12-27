package photos

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
)

var errMalformed = errors.New("malformed image")

// StripMetadata removes everything but the picture, its colour profile and its
// rotation. It fails rather than return a file it could not fully read.
func StripMetadata(data []byte, mime string) ([]byte, error) {
	switch mime {
	case "image/jpeg":
		return stripJPEG(data)
	case "image/png":
		return stripPNG(data)
	}
	return nil, errMalformed
}

func stripJPEG(d []byte) ([]byte, error) {
	if len(d) < 4 || d[0] != 0xFF || d[1] != 0xD8 {
		return nil, errMalformed
	}
	var body bytes.Buffer
	rotation := uint16(1)
	i := 2
	for {
		for i < len(d) && d[i] == 0xFF && i+1 < len(d) && d[i+1] == 0xFF {
			i++ // padding
		}
		if i+2 > len(d) || d[i] != 0xFF {
			return nil, errMalformed
		}
		m := d[i+1]
		if m == 0xD9 { // end of image: phones append more data after it
			break
		}
		if i+4 > len(d) {
			return nil, errMalformed
		}
		end := i + 2 + int(binary.BigEndian.Uint16(d[i+2:]))
		if end < i+4 || end > len(d) {
			return nil, errMalformed
		}
		payload := d[i+4 : end]
		keep := m < 0xE0 || m > 0xEF
		switch {
		case m == 0xFE: // comment
			keep = false
		case m == 0xE0, m == 0xEE && bytes.HasPrefix(payload, []byte("Adobe")):
			keep = true
		case m == 0xE2:
			keep = bytes.HasPrefix(payload, []byte("ICC_PROFILE\x00"))
		case m == 0xE1:
			if o := exifRotation(payload); o != 0 {
				rotation = o
			}
		}
		if keep {
			body.Write(d[i:end])
		}
		i = end
		if m == 0xDA { // compressed picture data runs until the next real marker
			start := i
			for i+1 < len(d) && !(d[i] == 0xFF && d[i+1] != 0 && (d[i+1] < 0xD0 || d[i+1] > 0xD7) && d[i+1] != 0xFF) {
				i++
			}
			if i+1 >= len(d) {
				return nil, errMalformed
			}
			body.Write(d[start:i])
		}
	}
	out := []byte{0xFF, 0xD8}
	if rotation != 1 {
		// The smallest EXIF block that holds only the rotation.
		out = append(out, 0xFF, 0xE1, 0, 34)
		out = append(out, "Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01"...)
		out = binary.BigEndian.AppendUint16(out, rotation)
		out = append(out, 0, 0, 0, 0, 0, 0)
	}
	out = append(out, body.Bytes()...)
	return append(out, 0xFF, 0xD9), nil
}

// exifRotation reads the orientation tag, or returns 0.
func exifRotation(p []byte) uint16 {
	t, ok := bytes.CutPrefix(p, []byte("Exif\x00\x00"))
	if !ok || len(t) < 8 {
		return 0
	}
	var order binary.ByteOrder = binary.BigEndian
	if t[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int(order.Uint32(t[4:]))
	if at < 8 || at+2 > len(t) {
		return 0
	}
	n := int(order.Uint16(t[at:]))
	for e := at + 2; n > 0 && e+12 <= len(t); e, n = e+12, n-1 {
		if order.Uint16(t[e:]) == 0x0112 {
			if v := order.Uint16(t[e+8:]); v >= 1 && v <= 8 {
				return v
			}
		}
	}
	return 0
}

var pngKeep = []string{"IHDR", "PLTE", "IDAT", "IEND", "tRNS", "gAMA", "cHRM", "sRGB", "iCCP", "cICP", "sBIT", "bKGD", "pHYs"}

func stripPNG(d []byte) ([]byte, error) {
	const sig = "\x89PNG\r\n\x1a\n"
	if !bytes.HasPrefix(d, []byte(sig)) {
		return nil, errMalformed
	}
	out := []byte(sig)
	for i := len(sig); ; {
		if i+12 > len(d) {
			return nil, errMalformed
		}
		n := int(binary.BigEndian.Uint32(d[i:]))
		if n > len(d)-i-12 {
			return nil, errMalformed
		}
		kind, end := string(d[i+4:i+8]), i+12+n
		if slices.Contains(pngKeep, kind) {
			out = append(out, d[i:end]...)
		}
		if kind == "IEND" {
			return out, nil
		}
		i = end
	}
}

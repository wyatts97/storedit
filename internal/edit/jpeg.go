package edit

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"io"
)

// WriteJPEG saves an edited photo. It carries over what the original says about
// itself (camera, date, place) and its colour profile, read from its start.
func WriteJPEG(w io.Writer, m image.Image, quality int, original io.Reader) error {
	var head [][]byte
	if original != nil {
		head = keepHeaders(bufio.NewReader(original))
	}
	if len(head) == 0 {
		return jpeg.Encode(w, m, &jpeg.Options{Quality: quality})
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: quality}); err != nil {
		return err
	}
	out := append([][]byte{b.Bytes()[:2]}, head...)
	for _, p := range append(out, b.Bytes()[2:]) {
		if _, err := w.Write(p); err != nil {
			return err
		}
	}
	return nil
}

// WriteJPEGExif encodes a JPEG with EXIF taken from another kind of file, such as a HEIC photo.
func WriteJPEGExif(w io.Writer, m image.Image, quality int, exif []byte) error {
	if len(exif) < 8 || len(exif) > 65000 {
		return jpeg.Encode(w, m, &jpeg.Options{Quality: quality})
	}
	seg := make([]byte, 0, 10+len(exif))
	seg = append(seg, 0xFF, 0xE1, byte((8+len(exif))>>8), byte(8+len(exif)))
	seg = append(append(seg, "Exif\x00\x00"...), exif...)
	upright(seg[10:])
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: quality}); err != nil {
		return err
	}
	for _, p := range [][]byte{b.Bytes()[:2], seg, b.Bytes()[2:]} {
		if _, err := w.Write(p); err != nil {
			return err
		}
	}
	return nil
}

// keepHeaders returns the EXIF and ICC segments of a JPEG, or nothing.
func keepHeaders(r *bufio.Reader) (out [][]byte) {
	if b, err := r.Peek(2); err != nil || b[0] != 0xFF || b[1] != 0xD8 {
		return nil
	}
	r.Discard(2)
	for range 256 {
		b, err := r.Peek(4)
		if err != nil || b[0] != 0xFF {
			return out
		}
		if b[1] == 0xFF {
			r.Discard(1)
			continue
		}
		l := int(binary.BigEndian.Uint16(b[2:]))
		if b[1] == 0xDA || b[1] == 0xD9 || l < 2 {
			return out
		}
		seg := make([]byte, 2+l)
		if _, err := io.ReadFull(r, seg); err != nil {
			return out
		}
		switch {
		case seg[1] == 0xE1 && bytes.HasPrefix(seg[4:], []byte("Exif\x00\x00")):
			upright(seg[10:])
			out = append(out, seg)
		case seg[1] == 0xE2 && bytes.HasPrefix(seg[4:], []byte("ICC_PROFILE\x00")):
			out = append(out, seg)
		}
	}
	return out
}

// upright clears the orientation, which has been applied, and unlinks the small
// picture inside the EXIF data, which still shows the photo before the edit.
func upright(t []byte) {
	if len(t) < 8 {
		return
	}
	var bo binary.ByteOrder = binary.LittleEndian
	if t[0] == 'M' {
		bo = binary.BigEndian
	}
	at := int64(bo.Uint32(t[4:]))
	if at < 8 || at+2 > int64(len(t)) {
		return
	}
	n := int64(bo.Uint16(t[at:]))
	for i := range n {
		e := at + 2 + 12*i
		if e+12 > int64(len(t)) {
			return
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			bo.PutUint16(t[e+8:], 1)
		}
	}
	if next := at + 2 + 12*n; next+4 <= int64(len(t)) {
		bo.PutUint32(t[next:], 0)
	}
}

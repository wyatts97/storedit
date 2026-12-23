package meta

import (
	"bytes"
	"encoding/binary"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The moving part of a photo. iPhones keep it in a video beside the photo, and write the same
// identifier in both: see Info.Live. Android phones put it in the photo, after the picture.

var (
	xmpItem   = regexp.MustCompile(`<[\w.-]+:Item\b[^>]*>`) // of the list of what is in the file
	xmpLength = regexp.MustCompile(`:Length\s*=\s*["'](\d{1,15})["']`)
	xmpMotion = regexp.MustCompile(`:Semantic\s*=\s*["']MotionPhoto["']`)
	xmpOffset = regexp.MustCompile(`:MicroVideoOffset(?:\s*=\s*["']|>\s*)(\d{1,15})`) // before that list, counted from the end
)

// Motion says where the video in a photo is, if there is one: where it begins and how long it is.
func Motion(r io.ReadSeeker, size int64, name string) (at, n int64) {
	switch ext := strings.ToLower(filepath.Ext(name)); {
	case ext == ".jpg" || ext == ".jpeg":
		if back := xmpVideo(jpegXMP(r)); back > 0 && back < size {
			if n = movie(r, size-back, size); n > 0 {
				return size - back, n
			}
		}
	case IsHEIC(name):
		if at, end := heifVideo(r, size); at > 0 {
			if n = movie(r, at, end); n > 0 {
				return at, n
			}
		}
	default:
		return 0, 0
	}
	if at = samsungVideo(r, size); at > 0 {
		if n = movie(r, at, size); n > 0 {
			return at, n
		}
	}
	return 0, 0
}

// xmpVideo is how far before the end of the file the video begins, or 0.
func xmpVideo(x []byte) (back int64) {
	num := func(m [][]byte) int64 {
		if m == nil {
			return 0
		}
		n, _ := strconv.ParseInt(string(m[1]), 10, 64)
		return n
	}
	found := false
	for _, it := range xmpItem.FindAll(x, 32) { // they follow each other to the end of the file
		if found = found || xmpMotion.Match(it); found {
			back += num(xmpLength.FindSubmatch(it))
		}
	}
	if found {
		return back
	}
	return num(xmpOffset.FindSubmatch(x))
}

// jpegXMP reads what a JPEG says about itself in XML.
func jpegXMP(r io.ReadSeeker) []byte {
	var h [4]byte
	for pos := int64(2); pos < 4<<20; {
		if !readAt(r, pos, h[:]) || h[0] != 0xFF {
			return nil
		}
		if h[1] == 0xFF { // fill byte
			pos++
			continue
		}
		l := int64(binary.BigEndian.Uint16(h[2:]))
		if h[1] == 0xDA || h[1] == 0xD9 || l < 2 {
			return nil
		}
		if h[1] == 0xE1 {
			b := make([]byte, l-2)
			if !readAt(r, pos+4, b) {
				return nil
			}
			if x, ok := bytes.CutPrefix(b, []byte("http://ns.adobe.com/xap/1.0/\x00")); ok {
				return x
			}
		}
		pos += 2 + l
	}
	return nil
}

// heifVideo finds the box that Google's phones, and newer ones of Samsung, put after the picture.
func heifVideo(r io.ReadSeeker, size int64) (at, end int64) {
	for pos := int64(0); pos < size; {
		kind, hd, l := boxAt(r, pos, size)
		if l == 0 {
			return 0, 0
		}
		if kind == "mpvd" {
			return pos + hd, pos + l
		}
		pos += l
	}
	return 0, 0
}

// samsungVideo reads the list of extras that Samsung puts at the very end of a photo.
func samsungVideo(r io.ReadSeeker, size int64) int64 {
	le := binary.LittleEndian
	var t [8]byte
	if size < 32 || !readAt(r, size-8, t[:]) || string(t[4:]) != "SEFT" {
		return 0
	}
	l := int64(le.Uint32(t[:]))
	dir := size - 8 - l
	if l < 12 || l > 64<<10 || dir < 0 {
		return 0
	}
	b := make([]byte, l)
	if !readAt(r, dir, b) || string(b[:4]) != "SEFH" {
		return 0
	}
	for p := 12; p+12 <= len(b); p += 12 { // each one's kind, how far before the list it is, and its size
		at := dir - int64(le.Uint32(b[p+4:]))
		if le.Uint16(b[p+2:]) != 0x0A30 || at < 0 || !readAt(r, at, t[:]) {
			continue
		}
		return at + 8 + min(int64(le.Uint32(t[4:])), 256) // after its name
	}
	return 0
}

// movie is how long the MP4 file from at on is, or 0 when there is none. Some phones write
// more behind it.
func movie(r io.ReadSeeker, at, end int64) int64 {
	index, pos := false, at
	for pos < end {
		kind, _, l := boxAt(r, pos, end)
		if l == 0 || pos == at && kind != "ftyp" || strings.Trim(kind, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 ") != "" {
			break
		}
		index = index || kind == "moov"
		pos += l
	}
	if !index {
		return 0
	}
	return pos - at
}

// boxAt reads the header of a box: its kind, how long that header is, and the whole box, or 0.
func boxAt(r io.ReadSeeker, pos, end int64) (kind string, hd, l int64) {
	var h [16]byte
	if pos+8 > end || !readAt(r, pos, h[:8]) {
		return "", 0, 0
	}
	l, hd = int64(binary.BigEndian.Uint32(h[:])), 8
	if l == 1 {
		if pos+16 > end || !readAt(r, pos+8, h[8:]) {
			return "", 0, 0
		}
		l, hd = int64(binary.BigEndian.Uint64(h[8:])), 16
	} else if l == 0 {
		l = end - pos
	}
	if l < hd || l > end-pos {
		return "", 0, 0
	}
	return string(h[4:8]), hd, l
}

func readAt(r io.ReadSeeker, at int64, b []byte) bool {
	if _, err := r.Seek(at, io.SeekStart); err != nil {
		return false
	}
	_, err := io.ReadFull(r, b)
	return err == nil
}

// appleLive finds the identifier in the notes that iPhones add to a photo.
func appleLive(b []byte) string {
	be := binary.BigEndian
	if len(b) < 16 || !bytes.HasPrefix(b, []byte("Apple iOS\x00")) {
		return ""
	}
	for i := range int(be.Uint16(b[14:])) {
		p := 16 + i*12
		if p+12 > len(b) {
			break
		}
		if be.Uint16(b[p:]) != 0x0011 {
			continue
		}
		n, off := int64(be.Uint32(b[p+4:])), int64(be.Uint32(b[p+8:]))
		if n < 5 || n > 100 || off+n > int64(len(b)) {
			break
		}
		id, _, _ := strings.Cut(string(b[off:off+n]), "\x00")
		return id
	}
	return ""
}

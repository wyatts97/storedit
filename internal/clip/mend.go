package clip

import (
	"encoding/binary"
	"os"
)

// mend leaves one description of the video in an MP4 that has more, if the whole video uses
// the same one. The filter extract_extradata adds the right one as the second, and browsers
// only look at the first. Nothing moves: what is left over becomes an empty part.
func mend(name string) error {
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	b, at, err := index(f)
	if err != nil || b == nil {
		return err
	}
	for range boxes(b, "mvex") { // in pieces, which name their description themselves
		return nil
	}
	changed := false
	for trak := range boxes(b, "trak") {
		for mdia := range boxes(trak, "mdia") {
			video := false
			for h := range boxes(mdia, "hdlr") {
				video = len(h) >= 12 && string(h[8:12]) == "vide"
			}
			if !video {
				continue
			}
			for minf := range boxes(mdia, "minf") {
				for stbl := range boxes(minf, "stbl") {
					changed = one(stbl) || changed
				}
			}
		}
	}
	if changed {
		_, err = f.WriteAt(b, at)
	}
	return err
}

// index reads the moov of an MP4, and says where it is.
func index(f *os.File) ([]byte, int64, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	for at := int64(0); at+8 <= fi.Size(); {
		var h [16]byte
		if _, err := f.ReadAt(h[:min(16, fi.Size()-at)], at); err != nil {
			return nil, 0, err
		}
		l, head := int64(binary.BigEndian.Uint32(h[:])), int64(8)
		switch l {
		case 0:
			l = fi.Size() - at
		case 1:
			l, head = int64(binary.BigEndian.Uint64(h[8:])), 16
		}
		if l < head || l > fi.Size()-at {
			break
		}
		if string(h[4:8]) == "moov" && l < 256<<20 {
			b := make([]byte, l-head)
			_, err := f.ReadAt(b, at+head)
			return b, at + head, err
		}
		at += l
	}
	return nil, 0, nil
}

// one does it for the tables of one track.
func one(stbl []byte) bool {
	be := binary.BigEndian
	var stsd, stsc []byte // the first with its size and name
	for b := stbl; len(b) >= 8; {
		l := int(be.Uint32(b))
		if l < 8 || l > len(b) {
			return false
		}
		switch string(b[4:8]) {
		case "stsd":
			stsd = b[:l]
		case "stsc":
			stsc = b[8:l]
		}
		b = b[l:]
	}
	if len(stsd) < 16 || be.Uint32(stsd[12:]) < 2 || len(stsc) < 8 {
		return false
	}
	runs := stsc[8:]
	n := int(be.Uint32(stsc[4:]))
	if n == 0 || n > len(runs)/12 {
		return false
	}
	used := be.Uint32(runs[8:])
	for i := range n {
		if be.Uint32(runs[i*12+8:]) != used {
			return false
		}
	}
	rest := stsd[16:]
	for i := uint32(1); len(rest) >= 8; i++ {
		l := int(be.Uint32(rest))
		if l < 8 || l > len(rest) {
			return false
		}
		if i < used {
			rest = rest[l:]
			continue
		}
		end := 16 + copy(stsd[16:], rest[:l])
		left := stsd[end:]
		if len(left) < 8 {
			return false
		}
		clear(left)
		be.PutUint32(left, uint32(len(left)))
		copy(left[4:], "free")
		be.PutUint32(stsd, uint32(end))
		be.PutUint32(stsd[12:], 1)
		for i := range n {
			be.PutUint32(runs[i*12+8:], 1)
		}
		return true
	}
	return false
}

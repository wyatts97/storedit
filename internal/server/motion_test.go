package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"storedit/internal/clip"
)

func mp4Box(kind string, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(b)+8)), kind...), b...)
}

// liveVideo is as much of an iPhone's video as Storedit reads.
func liveVideo(id string) []byte {
	be := binary.BigEndian
	tkhd := make([]byte, 84)
	be.PutUint32(tkhd[40:], 1<<16)
	be.PutUint32(tkhd[76:], 1920<<16)
	be.PutUint32(tkhd[80:], 1440<<16)
	key := mp4Box("mdta", []byte("com.apple.quicktime.content.identifier"))
	value := mp4Box("\x00\x00\x00\x01", mp4Box("data", []byte{0, 0, 0, 1, 0, 0, 0, 0}, []byte(id)))
	m := mp4Box("meta", mp4Box("hdlr", make([]byte, 24)), mp4Box("keys", []byte{0, 0, 0, 0, 0, 0, 0, 1}, key), mp4Box("ilst", value))
	return append(mp4Box("ftyp", []byte("qt  ")), mp4Box("moov", mp4Box("mvhd", make([]byte, 100)), mp4Box("trak", mp4Box("tkhd", tkhd)), m)...)
}

// livePhoto is a JPEG with the identifier in the notes of an iPhone.
func livePhoto(w int, id string) []byte {
	be := binary.BigEndian
	m := append([]byte("Apple iOS\x00\x00\x01MM"), 0, 1)
	m = be.AppendUint32(be.AppendUint32(be.AppendUint16(be.AppendUint16(m, 0x0011), 2), uint32(len(id)+1)), 32)
	m = append(append(append(m, 0, 0, 0, 0), id...), 0)
	b := be.AppendUint16(be.AppendUint32([]byte("Exif\x00\x00MM\x00*"), 8), 1)
	b = be.AppendUint32(be.AppendUint32(be.AppendUint16(be.AppendUint16(b, 0x927C), 7), uint32(len(m))), 26)
	b = append(append(b, 0, 0, 0, 0), m...)
	return segment(photo(w, 20), b)
}

// segment puts something into a JPEG, after its first bytes.
func segment(jpg, b []byte) []byte {
	return append(append(binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(b)+2)), b...), jpg[2:]...)
}

func motionPhoto(w int, video []byte) []byte {
	x := fmt.Sprintf("http://ns.adobe.com/xap/1.0/\x00<x><Container:Item Item:Semantic=\"MotionPhoto\" Item:Length=\"%d\"/></x>", len(video))
	return append(segment(photo(w, 20), []byte(x)), video...)
}

func TestMotionPhotos(t *testing.T) {
	h, s, _ := start(t)
	s.Live = true
	video, other := liveVideo("ONE-1"), liveVideo("TWO-2")
	for name, b := range map[string][]byte{
		"PXL_1.MP.jpg":   motionPhoto(40, video),
		"IMG_1.JPG":      livePhoto(41, "ONE-1"),
		"IMG_1 (2).MOV":  video, // its name was taken by the next one
		"IMG_1.MOV":      other,
		"IMG_2.JPG":      livePhoto(42, "ONE-1"), // another name, so another photo
		"IMG_3.JPG":      photo(43, 20),
		"IMG_3.MOV":      liveVideo("THREE-3"), // only the same name
		"Away/IMG_1.JPG": livePhoto(44, "ONE-1"),
	} {
		p := filepath.Join(s.Root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := func(dir, name string) (n int64) {
		t.Helper()
		if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE dir = ? AND name = ?`, dir, name).Scan(&n); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return
	}
	check := func(what string, n int64, want []byte) {
		t.Helper()
		live := must(t, "GET", fmt.Sprintf("%s/api/items/%d/facts", h.URL, n), "")["live"]
		c, b, _ := do(t, "GET", fmt.Sprintf("%s/api/motion/%d", h.URL, n), "")
		if want == nil && (live != false || c != 404) || want != nil && (live != true || c != 200 || b != string(want)) {
			t.Errorf("%s: live %v, answer %d with %d bytes", what, live, c, len(b))
		}
	}
	check("a photo with its video inside", id("", "PXL_1.MP.jpg"), video)
	check("a photo beside its video", id("", "IMG_1.JPG"), video)
	check("a photo with another name", id("", "IMG_2.JPG"), nil)
	check("a video that only has the same name", id("", "IMG_3.JPG"), nil)
	check("a photo in another folder", id("Away", "IMG_1.JPG"), nil)
	check("an ordinary photo", 1, nil)
	check("a video", id("", "IMG_1.MOV"), nil)

	// Players ask for parts, which are parts of the video and not of the photo.
	at := fmt.Sprintf("%s/api/motion/%d", h.URL, id("", "PXL_1.MP.jpg"))
	c, b, head := do(t, "GET", at, "", "Range", "bytes=4-7")
	if c != 206 || b != "ftyp" || head.Get("Content-Range") != fmt.Sprintf("bytes 4-7/%d", len(video)) || head.Get("Content-Type") != "video/mp4" {
		t.Errorf("a part: %d %q %v", c, b, head)
	}

	// What an import hid belongs to the photo of the same name, unless identifiers say otherwise.
	if _, err := s.Store.W.Exec(`UPDATE files SET hidden = 1 WHERE name = 'IMG_3.MOV'`); err != nil {
		t.Fatal(err)
	}
	check("a video that someone deleted", id("", "IMG_3.JPG"), nil)
	if _, err := s.Store.W.Exec(`INSERT INTO imported (source, ref, file) VALUES ('immich', 'x', ?)`, id("", "IMG_3.MOV")); err != nil {
		t.Fatal(err)
	}
	check("an imported photo", id("", "IMG_3.JPG"), liveVideo("THREE-3"))

	// An edited photo is not what the video shows.
	must(t, "POST", fmt.Sprintf("%s/api/items/%d/edits", h.URL, id("", "PXL_1.MP.jpg")), `{"crop":[0,0,1,0.5]}`)
	check("an edited photo", id("", "PXL_1.MP.jpg"), nil)
}

// TestLockedMotion: a locked photo still moves for its owner, and for nobody else.
func TestLockedMotion(t *testing.T) {
	h, s, _ := start(t)
	s.Live = true
	for name, b := range map[string][]byte{"IMG_1.JPG": livePhoto(41, "ONE-1"), "IMG_1.MOV": liveVideo("ONE-1")} {
		if err := os.WriteFile(filepath.Join(s.Root, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	var p, v int64
	s.Store.R.QueryRow(`SELECT id FROM files WHERE name = 'IMG_1.JPG'`).Scan(&p)
	s.Store.R.QueryRow(`SELECT id FROM files WHERE name = 'IMG_1.MOV'`).Scan(&v)
	code := func() int {
		c, _, _ := do(t, "GET", fmt.Sprintf("%s/api/motion/%d", h.URL, p), "")
		return c
	}
	call := func(method, path, body string) {
		t.Helper()
		if c, b, _ := do(t, method, h.URL+path, body); c >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, c, b)
		}
		s.settle(context.Background())
	}
	if code() != 200 {
		t.Fatal("it does not move before it is locked")
	}
	call("PUT", "/api/locked/pin", `{"pin":"2580"}`)
	call("POST", "/api/locked/add", idsOf(v)) // the photo is still in the library, for everyone
	if c := code(); c != 404 {
		t.Errorf("a photo shows the video that someone locked: %d", c)
	}
	call("POST", "/api/locked/add", idsOf(p))
	if c := code(); c != 200 {
		t.Errorf("both locked: %d", c)
	}
	call("DELETE", "/api/locked/open", "")
	if c := code(); c != 404 {
		t.Errorf("the album is closed: %d", c)
	}
}

// TestLightMotion: a video that a browser cannot play is made into one that it can.
func TestLightMotion(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	h, s, _ := start(t)
	p := filepath.Join(t.TempDir(), "in.mp4")
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x240:d=1:r=30", "-c:v", "libx265", "-x265-params", "log-level=none", "-tag:v", "hvc1", p).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot make HEVC here: %s", out)
	}
	video, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Root, "PXL_1.MP.jpg"), motionPhoto(40, video), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c, b, _ := do(t, "GET", h.URL+"/api/motion/2?light", ""); c != 422 || !strings.Contains(b, "ffmpeg") {
		t.Errorf("without ffmpeg: %d %s", c, b)
	}
	s.Clips = clip.Find()
	for range 2 { // made, and then found
		c, b, head := do(t, "GET", h.URL+"/api/motion/2?light", "")
		out := filepath.Join(t.TempDir(), "out.mp4")
		os.WriteFile(out, []byte(b), 0o644)
		is, err := s.Clips.Probe(context.Background(), out)
		if c != 200 || err != nil || is.Codec != "h264" || is.Length < 0.8 || head.Get("Content-Type") != "video/mp4" {
			t.Fatalf("lighter copy: %d %s, %+v, %v", c, head.Get("Content-Type"), is, err)
		}
	}
	if l, _ := os.ReadDir(filepath.Join(s.Uploads, ".studio")); len(l) != 1 {
		t.Errorf("left behind: %v", l)
	}
	if l, _ := os.ReadDir(filepath.Join(s.Uploads, ".partial")); len(l) != 0 {
		t.Errorf("left behind: %v", l)
	}
}

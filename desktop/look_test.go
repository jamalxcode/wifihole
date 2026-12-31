package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTurnedPhoto(t *testing.T) {
	// left half red, right half blue; held so that it must turn a quarter clockwise
	m := image.NewRGBA(image.Rect(0, 0, 400, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 400; x++ {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 200 {
				c = color.RGBA{0, 0, 255, 255}
			}
			m.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, m, nil)
	exif := []byte("\xFF\xE1\x00\x22Exif\x00\x00MM\x00\x2A\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	photo := append(append([]byte{0xFF, 0xD8}, exif...), b.Bytes()[2:]...)
	if o := orientation(photo); o != 6 {
		t.Fatal("orientation", o)
	}
	s := square(m, 40, 6)
	if r, _, _, _ := s.At(20, 3).RGBA(); r < 0xf000 { // red was left, so it ends up on top
		t.Error("turned the wrong way")
	}
	p := filepath.Join(t.TempDir(), "p.JPG")
	_ = os.WriteFile(p, photo, 0o600)
	if !strings.HasPrefix(thumb(p), "data:image/jpeg;base64,") {
		t.Error("no picture")
	}
	_ = os.WriteFile(p, photo[:300], 0o600)
	if thumb(p) != "" {
		t.Error("a broken photo has a picture")
	}
	for i := range photo[:60] { // damaged headers must not crash it
		orientation(photo[:i])
	}
}

func TestInspectAndPaste(t *testing.T) {
	d := t.TempDir()
	_ = os.MkdirAll(filepath.Join(d, "in", "deep"), 0o755)
	_ = os.WriteFile(filepath.Join(d, "in", "deep", "a"), make([]byte, 1000), 0o600)
	_ = os.WriteFile(filepath.Join(d, "b"), make([]byte, 24), 0o600)
	a := &App{}
	if l := a.Inspect([]string{filepath.Join(d, "in"), filepath.Join(d, "b"), filepath.Join(d, "gone")}); l.Files != 2 || l.Total != 1024 {
		t.Error(l)
	}
	if _, err := a.PastePicture("aGVsbG8="); err == nil {
		t.Error("took something that is no picture")
	}
	if err := a.Open("nothing"); err != nil {
		t.Error(err)
	}
}

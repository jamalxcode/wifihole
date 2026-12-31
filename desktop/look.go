package main

// What the window needs besides the engine: small pictures, a look at what is about to be
// sent, pasting, opening, and the language.

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed frontend/words/ar.json
var arabic embed.FS

var arabicWords = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	b, _ := arabic.ReadFile("frontend/words/ar.json")
	_ = json.Unmarshal(b, &m)
	return m
})

func (a *App) lang() string {
	if a.eng != nil {
		if l := a.eng.Settings().Lang; l != "" {
			return l
		}
	}
	return systemLang()
}

// say puts a sentence into the chosen language, for the few windows that the system draws.
func (a *App) say(s string) string {
	if a.lang() == "ar" {
		if t := arabicWords()[s]; t != "" {
			return t
		}
	}
	return s
}

func (a *App) SetLook(lang string, quiet, learned bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	if lang != "en" && lang != "ar" {
		lang = ""
	}
	return a.eng.SetLook(lang, quiet, learned)
}

// ---- small pictures. They are made when asked for and never saved.

var drawing sync.Mutex // one at a time: a large photo takes a lot of memory

func thumb(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".gif":
	default:
		return ""
	}
	drawing.Lock()
	defer drawing.Unlock()
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() || st.Size() > 60<<20 {
		return ""
	}
	c, kind, err := image.DecodeConfig(f)
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > 20000 || c.Height > 20000 || c.Width*c.Height > 60_000_000 {
		return ""
	}
	turn := 1
	if kind == "jpeg" {
		_, _ = f.Seek(0, io.SeekStart)
		head := make([]byte, 64<<10)
		n, _ := io.ReadFull(f, head)
		turn = orientation(head[:n])
	}
	_, _ = f.Seek(0, io.SeekStart)
	m, _, err := image.Decode(f)
	if err != nil {
		return ""
	}
	var b bytes.Buffer
	if jpeg.Encode(&b, square(m, 112, turn), &jpeg.Options{Quality: 80}) != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

// square cuts out the middle, shrinks it, and turns it the way the camera was held.
func square(m image.Image, size, turn int) image.Image {
	b := m.Bounds()
	side := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	const n = 3 // samples in each direction, to keep it smooth
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			u, v, e := x, y, size-1
			switch turn {
			case 2:
				u = e - x
			case 3:
				u, v = e-x, e-y
			case 4:
				v = e - y
			case 5:
				u, v = y, x
			case 6:
				u, v = y, e-x
			case 7:
				u, v = e-y, e-x
			case 8:
				u, v = e-y, x
			}
			var r, g, bl uint32
			for i := 0; i < n*n; i++ {
				px := x0 + (u*n+i%n)*side/(size*n)
				py := y0 + (v*n+i/n)*side/(size*n)
				cr, cg, cb, ca := m.At(px, py).RGBA()
				white := 0xffff - ca // see-through parts become white
				r, g, bl = r+(cr+white)>>8, g+(cg+white)>>8, bl+(cb+white)>>8
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / (n * n)), uint8(g / (n * n)), uint8(bl / (n * n)), 255})
		}
	}
	return out
}

// orientation reads how a photo was held from its header. 1 means upright.
func orientation(b []byte) int {
	for i := 2; i+10 < len(b) && b[i] == 0xFF; {
		kind, size := b[i+1], int(b[i+2])<<8|int(b[i+3])
		end := i + 2 + size
		if kind == 0xDA || size < 2 {
			return 1
		}
		if kind == 0xE1 && end <= len(b) && size > 20 && string(b[i+4:i+10]) == "Exif\x00\x00" {
			t := b[i+10 : end]
			two := func(o int) int {
				if o < 0 || o+2 > len(t) {
					return 0
				}
				if t[0] == 'I' {
					return int(t[o]) | int(t[o+1])<<8
				}
				return int(t[o])<<8 | int(t[o+1])
			}
			at := two(4)<<16 | two(6)
			if t[0] == 'I' {
				at = two(6)<<16 | two(4)
			}
			for k, n := 0, two(at); k < n && k < 200; k++ {
				if two(at+2+k*12) == 0x112 {
					if v := two(at + 10 + k*12); v >= 1 && v <= 8 {
						return v
					}
					return 1
				}
			}
			return 1
		}
		i = end
	}
	return 1
}

// Thumb is the small picture beside a transfer. It takes the transfer's id, not a path.
func (a *App) Thumb(id string) string {
	if a.shut() {
		return ""
	}
	a.mu.Lock()
	t := a.last[id]
	a.mu.Unlock()
	if len(t.Paths) == 0 || t.Count > 1 {
		return ""
	}
	return thumb(t.Paths[0])
}

// Look describes the files that are ready to send.
type Look struct {
	Files  int      `json:"files"`
	Total  int64    `json:"total"`
	More   bool     `json:"more"` // stopped counting: it is a very large folder
	Thumbs []string `json:"thumbs"`
}

func (a *App) Inspect(paths []string) Look {
	l := Look{Thumbs: []string{}}
	if a.shut() {
		return l
	}
	until := time.Now().Add(2 * time.Second)
	for _, p := range paths {
		_ = filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
			if err != nil || l.More {
				return nil
			}
			if time.Now().After(until) {
				l.More = true
				return fs.SkipAll
			}
			if st, err := os.Stat(q); err == nil && st.Mode().IsRegular() {
				l.Files++
				l.Total += st.Size()
			}
			return nil
		})
	}
	for _, p := range paths {
		if len(l.Thumbs) == 3 || time.Now().After(until) {
			break
		}
		if t := thumb(p); t != "" {
			l.Thumbs = append(l.Thumbs, t)
		}
	}
	return l
}

// ---- pasting. A picture or text becomes a file for as long as the app is open.

func pasteDir() string { return filepath.Join(os.TempDir(), "wifihole-paste") }

func (a *App) pasted(name, ext string, b []byte) ([]string, error) {
	if len(b) == 0 || len(b) > 200<<20 {
		return nil, errors.New("there is nothing to paste")
	}
	d := pasteDir()
	if err := os.MkdirAll(d, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(d, name+" "+time.Now().Format("2006-01-02 15.04.05")+ext)
	return []string{p}, os.WriteFile(p, b, 0o600)
}

// Paste returns what was copied: files as they are, or a picture or text as a new file.
func (a *App) Paste() ([]string, error) {
	if a.shut() {
		return nil, errLocked
	}
	if l := clipFiles(); len(l) > 0 {
		return l, nil
	}
	if b := clipPicture(); len(b) > 0 {
		return a.pasted("Picture", ".png", b)
	}
	s, err := runtime.ClipboardGetText(a.ctx)
	if err != nil || strings.TrimSpace(s) == "" {
		return nil, errors.New("there is nothing to paste")
	}
	return a.pasted("Text", ".txt", []byte(s))
}

// PastePicture takes a picture that the window read itself, which is how it works on Windows.
func (a *App) PastePicture(data string) ([]string, error) {
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil || !bytes.HasPrefix(b, []byte("\x89PNG")) {
		return nil, errors.New("there is nothing to paste")
	}
	return a.pasted("Picture", ".png", b)
}

// Open opens one received file in its usual app. It takes a transfer's id, not a path.
func (a *App) Open(id string) error {
	if a.shut() {
		return errLocked
	}
	a.mu.Lock()
	t := a.last[id]
	a.mu.Unlock()
	if t.Dir != "in" || t.State != "done" || len(t.Paths) != 1 {
		return nil
	}
	if _, err := os.Stat(t.Paths[0]); err != nil {
		return errors.New("that file isn't there any more")
	}
	return openFile(t.Paths[0])
}

// Chime is the small sound when files arrive.
func (a *App) Chime() {
	if a.eng != nil && !a.eng.Settings().Quiet {
		chime()
	}
}

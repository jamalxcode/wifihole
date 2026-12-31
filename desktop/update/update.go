// Package update looks for a newer Wifihole. It is the only part of the app that uses the
// internet, and only after the person presses "Check for updates". It sends nothing about
// the device or the person; like any website, GitHub sees the internet address that asks.
//
// What it finds counts only if it is signed with the owner's key, so nobody who gets into
// the download page can hand out a changed app.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Version is this app's version. wails.json and android/app/build.gradle must say the same.
const Version = "2.4.0"

// PublicKey checks the signature. The secret half is never in this repo.
var PublicKey = "N/Kv885MQXQgmvjTyaX23EJv+L1Ln/+Prc6XEH88MU4="

var site = "https://raw.githubusercontent.com/jamalxcode/wifihole/"

type File struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// News describes one version.
type News struct {
	Version string          `json:"version"`
	Commit  string          `json:"commit"` // where the files are, so they always belong together
	Notes   string          `json:"notes"`
	NotesAr string          `json:"notesAr"`
	Files   map[string]File `json:"files"` // by operating system: darwin, windows, android
}

// Signed is what update.json holds.
type Signed struct {
	News string `json:"news"` // base64 of the JSON that was signed
	Sig  string `json:"sig"`
}

var (
	errReach  = errors.New("couldn't reach GitHub. Check your internet connection")
	errUnsure = errors.New("the update isn't signed by the owner of Wifihole, so it wasn't used")
	commitRe  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	nameRe    = regexp.MustCompile(`^Wifihole-[a-z]+\.[a-z]+$`)
)

// Sign makes the contents of update.json.
func Sign(n News, key ed25519.PrivateKey) ([]byte, error) {
	b, err := json.Marshal(n)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(Signed{base64.StdEncoding.EncodeToString(b), base64.StdEncoding.EncodeToString(ed25519.Sign(key, b))}, "", " ")
}

func open(b []byte) (*News, error) {
	var s Signed
	pub, err := base64.StdEncoding.DecodeString(PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize || json.Unmarshal(b, &s) != nil {
		return nil, errUnsure
	}
	news, e1 := base64.StdEncoding.DecodeString(s.News)
	sig, e2 := base64.StdEncoding.DecodeString(s.Sig)
	var n News
	if e1 != nil || e2 != nil || !ed25519.Verify(pub, news, sig) || json.Unmarshal(news, &n) != nil || !commitRe.MatchString(n.Commit) {
		return nil, errUnsure
	}
	return &n, nil
}

func get(ctx context.Context, url string) (io.ReadCloser, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "Wifihole") // the same for everybody
	a, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return errReach }}).Do(r)
	if err != nil {
		return nil, errReach
	}
	if a.StatusCode != http.StatusOK {
		a.Body.Close()
		return nil, errReach
	}
	return a.Body, nil
}

// Newer compares versions such as 2.10.0 and 2.9.1.
func Newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var p, q int
		if i < len(x) {
			p, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			q, _ = strconv.Atoi(y[i])
		}
		if p != q {
			return p > q
		}
	}
	return false
}

// Check returns the newest version, or nil if this is it.
func Check() (*News, error) {
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	r, err := get(ctx, site+"downloads/update.json")
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, 64<<10))
	if err != nil {
		return nil, errReach
	}
	n, err := open(b)
	if err != nil {
		return nil, err
	}
	if f, ok := n.Files[runtime.GOOS]; !ok || !nameRe.MatchString(f.Name) || !Newer(n.Version, Version) {
		return nil, nil // never backwards
	}
	return n, nil
}

// Download fetches this system's file and checks it before anything uses it.
func (n *News) Download(to string, progress func(percent int)) (err error) {
	f := n.Files[runtime.GOOS]
	if !nameRe.MatchString(f.Name) || f.Size < 1 || f.Size > 300<<20 {
		return errUnsure
	}
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Minute)
	defer stop()
	r, err := get(ctx, site+n.Commit+"/"+f.Name)
	if err != nil {
		return err
	}
	defer r.Close()
	o, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if e := o.Close(); err == nil {
			err = e
		}
		if err != nil {
			os.Remove(to)
		}
	}()
	h := sha256.New()
	buf := make([]byte, 128<<10)
	var got int64
	last := -1
	for {
		k, e := r.Read(buf)
		if got += int64(k); got > f.Size {
			return errUnsure
		}
		h.Write(buf[:k])
		if _, err := o.Write(buf[:k]); err != nil {
			return err
		}
		if p := int(got * 100 / f.Size); p != last && progress != nil {
			last = p
			progress(p)
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return errors.New("the download was interrupted. Try again")
		}
	}
	if got != f.Size {
		return errors.New("the download was interrupted. Try again")
	}
	if hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return errUnsure
	}
	return o.Sync()
}

func (n *News) String() string { return fmt.Sprintf("%s at %s", n.Version, n.Commit) }

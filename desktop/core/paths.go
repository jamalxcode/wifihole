package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Item struct {
	Name string // relative, forward slashes
	Size int64
	Time int64 // last change, so a changed file is never resumed
	Open func() (*os.File, error)
	path string // where it is here; never sent
}

// fileItem opens a file on disk, but only if it is still the one that was offered.
func fileItem(name, path string, st os.FileInfo) Item {
	size, at := st.Size(), st.ModTime().UnixMilli()
	return Item{Name: name, Size: size, Time: at, path: path, Open: func() (*os.File, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		if now, err := f.Stat(); err != nil || now.Size() != size || now.ModTime().UnixMilli() != at {
			f.Close()
			return nil, errChanged
		}
		return f, nil
	}}
}

var errChanged = errors.New("changed")

// collect turns dropped files and folders into a flat list. Links are not followed.
func collect(paths []string) ([]Item, error) {
	var out []Item
	for _, p := range paths {
		p = filepath.Clean(p)
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		base := filepath.Base(p)
		if !st.IsDir() {
			if !st.Mode().IsRegular() {
				return nil, fmt.Errorf("%s is not a normal file", base)
			}
			out = append(out, fileItem(base, p, st))
			continue
		}
		err = filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() || d.Name() == ".DS_Store" || d.Name() == "Thumbs.db" {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(p, q)
			if err != nil {
				return err
			}
			out = append(out, fileItem(base+"/"+filepath.ToSlash(rel), q, fi))
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, errors.New("there are no files in there to send")
	}
	if len(out) > maxFiles {
		return nil, fmt.Errorf("that is %d files; the limit is %d, so zip the folder first", len(out), maxFiles)
	}
	return out, nil
}

var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

func init() {
	for i := '1'; i <= '9'; i++ {
		reserved["com"+string(i)] = true
		reserved["lpt"+string(i)] = true
	}
}

// cleanName makes a name from another device safe to show and to use on disk.
func cleanName(s string) string {
	s = strings.ToValidUTF8(s, "_")
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F:
			return -1 // text-direction tricks that can disguise "exe" as "jpg"
		case unicode.IsControl(r), strings.ContainsRune(`<>:"/\|?*`, r):
			return '_'
		}
		return r
	}, s)
	s = strings.TrimRight(strings.TrimSpace(s), ". ")
	if len(s) > 180 {
		ext := filepath.Ext(s)
		if len(ext) > 20 {
			ext = ""
		}
		cut := 180 - len(ext)
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + ext
	}
	if s == "" {
		return "file"
	}
	stem, _, _ := strings.Cut(strings.ToLower(s), ".")
	if reserved[stem] {
		s = "_" + s
	}
	return s
}

// cleanPath returns safe path parts. ".." and absolute paths cannot survive it.
func cleanPath(name string) []string {
	var parts []string
	for _, p := range strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' }) {
		if p == "." || p == ".." {
			continue
		}
		parts = append(parts, cleanName(p))
	}
	if len(parts) == 0 {
		return []string{"file"}
	}
	if len(parts) > 32 {
		parts = append(parts[:31], parts[len(parts)-1])
	}
	return parts
}

func uniquePath(p string) string {
	if _, err := os.Lstat(p); err != nil {
		return p
	}
	dir, base := filepath.Split(p)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" {
		stem, ext = base, ""
	}
	for i := 1; ; i++ {
		q := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Lstat(q); err != nil {
			return q
		}
	}
}

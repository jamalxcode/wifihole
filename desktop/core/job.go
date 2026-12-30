package core

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	keepParts = 3 * 24 * time.Hour
	tailSize  = 1 << 20
)

// job is one incoming transfer on disk. Finished files move to their final place at once;
// the unfinished one waits in .incoming, so a broken transfer continues where it stopped.
type job struct {
	root, dir string
	files     []fileInfo
	next      int // first file that isn't finished
	have      int64
	tops      map[string]string
	kept      []string
	log       *os.File
	part      *os.File
}

type jobLine struct {
	I    int    `json:"i"`
	Top  string `json:"top,omitempty"`
	At   string `json:"at,omitempty"`
	Kept string `json:"kept,omitempty"`
}

func jobKey(sender string, files []fileInfo) string {
	h := sha256.New()
	h.Write([]byte(sender))
	for _, f := range files {
		h.Write([]byte("\n" + strconv.FormatInt(f.Size, 10) + " " + strconv.FormatInt(f.Time, 10) + " " + f.Name))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func openJob(root, key string, files []fileInfo) (*job, error) {
	j := &job{root: root, dir: filepath.Join(root, ".incoming", key[:24]), files: files, tops: map[string]string{}}
	if err := os.MkdirAll(j.dir, 0o755); err != nil {
		return nil, err
	}
	hideFolder(filepath.Join(root, ".incoming"))
	p := filepath.Join(j.dir, "log")
	if b, err := os.ReadFile(p); err == nil {
		s := bufio.NewScanner(bytes.NewReader(b))
		s.Buffer(nil, 1<<20)
		for s.Scan() {
			var l jobLine
			if json.Unmarshal(s.Bytes(), &l) != nil || l.I != j.next || l.I >= len(files) {
				break
			}
			if l.Top != "" {
				j.tops[l.Top] = l.At
			}
			if l.Kept != "" {
				j.kept = append(j.kept, l.Kept)
			}
			j.have += files[l.I].Size
			j.next++
		}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	j.log = f
	return j, nil
}

func (j *job) partPath() string { return filepath.Join(j.dir, "part"+strconv.Itoa(j.next)) }

// offset says how much of the unfinished file is here, with a fingerprint of its last
// megabyte so the sender can confirm that it is still the same file.
func (j *job) offset() (int64, string) {
	if j.next >= len(j.files) {
		return 0, ""
	}
	f, err := os.Open(j.partPath())
	if err != nil {
		return 0, ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 || st.Size() > j.files[j.next].Size {
		return 0, ""
	}
	t, err := tailHash(f, st.Size())
	if err != nil {
		return 0, ""
	}
	return st.Size(), t
}

func tailHash(r io.ReaderAt, end int64) (string, error) {
	n := min(end, tailSize)
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(r, end-n, n)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (j *job) open(offset int64) error {
	f, err := os.OpenFile(j.partPath(), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err = f.Truncate(offset); err == nil {
		_, err = f.Seek(offset, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return err
	}
	j.part = f
	return nil
}

// finish moves the completed file into place. Nothing that is already there is replaced.
func (j *job) finish() error {
	if err := j.part.Close(); err != nil {
		return err
	}
	from := j.partPath()
	j.part = nil
	parts := cleanPath(j.files[j.next].Name)
	l := jobLine{I: j.next}
	var final string
	if len(parts) == 1 {
		final = uniquePath(filepath.Join(j.root, parts[0]))
		l.Kept = final
	} else {
		top, ok := j.tops[parts[0]]
		if !ok {
			top = uniquePath(filepath.Join(j.root, parts[0]))
			j.tops[parts[0]] = top
			l.Top, l.At, l.Kept = parts[0], top, top
		}
		final = filepath.Join(append([]string{top}, parts[1:]...)...)
		if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
			return err
		}
		final = uniquePath(final)
	}
	if err := os.Rename(from, final); err != nil {
		return err
	}
	if t := j.files[j.next].Time; t > 0 {
		_ = os.Chtimes(final, time.Now(), time.UnixMilli(t))
	}
	markDownloaded(final)
	if l.Kept != "" {
		j.kept = append(j.kept, l.Kept)
	}
	b, _ := json.Marshal(l)
	if _, err := j.log.Write(append(b, '\n')); err != nil {
		return err
	}
	j.next++
	return nil
}

// close keeps the unfinished file for later unless drop is set.
func (j *job) close(drop bool) {
	if j.part != nil {
		j.part.Close()
	}
	j.log.Close()
	if drop {
		_ = os.RemoveAll(j.dir)
		_ = os.Remove(filepath.Join(j.root, ".incoming")) // only if empty
	}
}

func dropJob(root, key string) { _ = os.RemoveAll(filepath.Join(root, ".incoming", key[:24])) }

func cleanJobs(root string) {
	top := filepath.Join(root, ".incoming")
	l, _ := os.ReadDir(top)
	for _, d := range l {
		newest := time.Time{}
		in, _ := os.ReadDir(filepath.Join(top, d.Name()))
		for _, f := range in {
			if i, err := f.Info(); err == nil && i.ModTime().After(newest) {
				newest = i.ModTime()
			}
		}
		if time.Since(newest) > keepParts {
			_ = os.RemoveAll(filepath.Join(top, d.Name()))
		}
	}
	_ = os.Remove(top)
}

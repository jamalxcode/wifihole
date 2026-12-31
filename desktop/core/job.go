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
	"strings"
	"time"
)

const (
	keepParts = 24 * time.Hour
	tailSize  = 1 << 20
)

// job is one incoming transfer: what is here already, and where the rest goes.
type job interface {
	at() (next int, have int64)
	offset() (int64, string)
	open(offset int64) (io.Writer, error)
	finish() error
	results() []string
	close(drop bool) // keeps the unfinished file for later unless drop is set
}

func (e *Engine) openJob(folder, key string, files []fileInfo) (job, error) {
	if e.phone != nil {
		return openPhoneJob(e.phone, e.dir, key, files)
	}
	return openDiskJob(folder, key, files)
}

func (e *Engine) dropJob(folder, key string) {
	if e.phone != nil {
		dropPhoneJob(e.phone, phoneNotes(e.dir, key))
		return
	}
	_ = os.RemoveAll(filepath.Join(folder, ".incoming", key[:24]))
}

func (e *Engine) cleanJobs(folder string) {
	if e.phone != nil {
		cleanPhoneJobs(e.phone, e.dir)
		return
	}
	cleanDiskJobs(folder)
}

func (e *Engine) freeSpace(folder string) (int64, error) {
	if e.phone != nil {
		return e.phone.Free(), nil
	}
	return freeSpace(folder)
}

// diskJob is an incoming transfer on a computer. Finished files move to their final place at once;
// the unfinished one waits in .incoming, so a broken transfer continues where it stopped.
type diskJob struct {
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

func openDiskJob(root, key string, files []fileInfo) (*diskJob, error) {
	j := &diskJob{root: root, dir: filepath.Join(root, ".incoming", key[:24]), files: files, tops: map[string]string{}}
	// Everything starts in here, so what is set for this folder also holds for the finished files.
	if err := os.MkdirAll(j.dir, 0o700); err != nil {
		return nil, err
	}
	hideFolder(filepath.Join(root, ".incoming"))
	onlyMe(filepath.Join(root, ".incoming"))
	p := filepath.Join(j.dir, "progress")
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

func (j *diskJob) at() (int, int64)  { return j.next, j.have }
func (j *diskJob) results() []string { return j.kept }

func (j *diskJob) partPath() string { return filepath.Join(j.dir, "part"+strconv.Itoa(j.next)) }

// offset says how much of the unfinished file is here, with a fingerprint of its last
// megabyte so the sender can confirm that it is still the same file.
func (j *diskJob) offset() (int64, string) {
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

func (j *diskJob) open(offset int64) (io.Writer, error) {
	f, err := os.OpenFile(j.partPath(), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	if err = f.Truncate(offset); err == nil {
		_, err = f.Seek(offset, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	j.part = f
	return f, nil
}

// finish moves the completed file into place. Nothing that is already there is replaced.
func (j *diskJob) finish() error {
	if err := j.part.Close(); err != nil {
		return err
	}
	from := j.partPath()
	j.part = nil
	parts := cleanPath(j.files[j.next].Name)
	if strings.EqualFold(parts[0], ".incoming") { // that one is ours, and it gets cleaned out
		parts[0] = "_incoming"
	}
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
		if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
			return err
		}
		final = uniquePath(final)
	}
	if err := rename(from, final); err != nil {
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

func (j *diskJob) close(drop bool) {
	if j.part != nil {
		j.part.Close()
	}
	j.log.Close()
	if drop {
		_ = os.RemoveAll(j.dir)
		_ = os.Remove(filepath.Join(j.root, ".incoming")) // only if empty
	}
}

func cleanDiskJobs(root string) {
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

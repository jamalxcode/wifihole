package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Phone is what the engine needs from Android, where apps can't use files and networks
// directly. Files are passed as descriptors that the engine then owns.
type Phone interface {
	Free() int64
	Create(path string) (token string, err error) // a new unfinished file, relative path
	Open(token string, write bool) (fd int, err error)
	Commit(token string) error
	Delete(token string)
	OpenSource(token string) (fd int, err error)
	Bind(fd int)      // ties a socket to the Wi-Fi, even if mobile data is the default
	Networks() string // "192.168.1.5/24 10.0.0.2/8"
}

func (e *Engine) UsePhone(p Phone) { e.phone = p }

// PhoneItem is a file the user picked on the phone.
type PhoneItem struct {
	Token string `json:"token"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Time  int64  `json:"time"`
}

func (e *Engine) SendPhone(peerID string, l []PhoneItem) (string, error) {
	return e.send(newID(), peerID, func() ([]Item, error) {
		var out []Item
		for _, x := range l {
			out = append(out, Item{Name: x.Name, Size: x.Size, Time: x.Time, path: x.Token, Open: func() (*os.File, error) { return adopt(e.phone.OpenSource(x.Token)) }})
		}
		if len(out) == 0 || len(out) > maxFiles {
			return nil, errors.New("choose between 1 and " + strconv.Itoa(maxFiles) + " files")
		}
		return out, nil
	})
}

func adopt(fd int, err error) (*os.File, error) {
	if err != nil {
		return nil, err
	}
	if fd < 0 {
		return nil, errors.New("can't open the file")
	}
	return os.NewFile(uintptr(fd), "phone"), nil
}

func phoneNets(s string) []*net.IPNet {
	var out []*net.IPNet
	for _, x := range strings.Fields(s) {
		ip, n, err := net.ParseCIDR(x)
		if err != nil || ip.To4() == nil {
			continue
		}
		if ones, _ := n.Mask.Size(); ones >= 8 && ones <= 30 {
			out = append(out, &net.IPNet{IP: ip.To4(), Mask: net.CIDRMask(ones, 32)})
		}
	}
	return out
}

// control ties a new socket to the Wi-Fi before it is used.
func (e *Engine) control(_, _ string, c syscall.RawConn) error {
	if e.phone == nil {
		return nil
	}
	return c.Control(func(fd uintptr) { e.phone.Bind(int(fd)) })
}

// phoneJob is an incoming transfer on a phone. Its notes say which files are here, so that it
// can continue after a break. They are deleted as soon as the transfer is over.
type phoneJob struct {
	p     Phone
	notes string
	files []fileInfo
	next  int
	have  int64
	saved []string
	token string // the unfinished file
	part  *os.File
}

type phoneNote struct {
	I     int    `json:"i"`
	Part  string `json:"part,omitempty"`
	Saved string `json:"saved,omitempty"`
}

func phoneNotes(dir, key string) string { return filepath.Join(dir, "incoming", key[:24]) }

func readNotes(path string) []phoneNote {
	b, _ := os.ReadFile(path)
	var out []phoneNote
	for _, l := range bytes.Split(b, []byte("\n")) {
		var n phoneNote
		if len(l) == 0 || json.Unmarshal(l, &n) != nil {
			break
		}
		out = append(out, n)
	}
	return out
}

func openPhoneJob(p Phone, dir, key string, files []fileInfo) (*phoneJob, error) {
	j := &phoneJob{p: p, notes: phoneNotes(dir, key), files: files}
	if err := os.MkdirAll(filepath.Dir(j.notes), 0o700); err != nil {
		return nil, err
	}
	for _, n := range readNotes(j.notes) {
		if n.I != j.next || n.I >= len(files) {
			continue
		}
		if n.Saved != "" {
			j.saved = append(j.saved, n.Saved)
			j.have += files[n.I].Size
			j.next++
			j.token = ""
		} else {
			j.token = n.Part
		}
	}
	return j, nil
}

func (j *phoneJob) note(n phoneNote) error {
	f, err := os.OpenFile(j.notes, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	b, _ := json.Marshal(n)
	_, err = f.Write(append(b, '\n'))
	return err
}

func (j *phoneJob) at() (int, int64)  { return j.next, j.have }
func (j *phoneJob) results() []string { return j.saved }

func (j *phoneJob) offset() (int64, string) {
	if j.token == "" || j.next >= len(j.files) {
		return 0, ""
	}
	f, err := adopt(j.p.Open(j.token, false))
	if err != nil {
		j.token = "" // the system or the user removed it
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

func (j *phoneJob) open(offset int64) (io.Writer, error) {
	if j.token == "" {
		t, err := j.p.Create(strings.Join(cleanPath(j.files[j.next].Name), "/"))
		if err != nil {
			return nil, err
		}
		j.token = t
		if err := j.note(phoneNote{I: j.next, Part: t}); err != nil {
			return nil, err
		}
	}
	f, err := adopt(j.p.Open(j.token, true))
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

func (j *phoneJob) finish() error {
	err := j.part.Close()
	j.part = nil
	if err != nil {
		return err
	}
	if err := j.p.Commit(j.token); err != nil {
		return err
	}
	if err := j.note(phoneNote{I: j.next, Saved: j.token}); err != nil {
		return err
	}
	j.saved = append(j.saved, j.token)
	j.token = ""
	j.next++
	return nil
}

func (j *phoneJob) close(drop bool) {
	if j.part != nil {
		j.part.Close()
	}
	if drop {
		if j.token != "" {
			j.p.Delete(j.token)
		}
		_ = os.Remove(j.notes)
	}
}

func dropPhoneJob(p Phone, notes string) {
	part := ""
	for _, n := range readNotes(notes) {
		part = n.Part
	}
	if part != "" {
		p.Delete(part)
	}
	_ = os.Remove(notes)
}

func cleanPhoneJobs(p Phone, dir string) {
	l, _ := os.ReadDir(filepath.Join(dir, "incoming"))
	for _, d := range l {
		if i, err := d.Info(); err == nil && time.Since(i.ModTime()) > keepParts {
			dropPhoneJob(p, filepath.Join(dir, "incoming", d.Name()))
		}
	}
}

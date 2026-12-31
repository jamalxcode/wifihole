package core

import (
	"crypto/ecdsa"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Friend is one of my other devices, as this device knows it.
type Friend struct {
	Name string `json:"name"`
	OS   string `json:"os"`
	Kind string `json:"kind,omitempty"`
	Cert []byte `json:"cert"` // its SHA-256 is the device's id

	Ask bool   `json:"ask,omitempty"` // another device brought it in; nobody has said yes here
	By  string `json:"by,omitempty"`  // which one
	Out string `json:"out,omitempty"` // the device on which it was removed; it waits for an answer here
}

// sure says whether files may go to it and come from it.
func (f Friend) sure() bool { return !f.Ask && f.Out == "" }

// Book is everything a device knows about the others. It never leaves the device. There is no
// key in it that several devices share: each pair works out its own from the two private keys,
// and stores it nowhere.
type Book struct {
	Me      string            `json:"me,omitempty"` // whose book it is
	Friends map[string]Friend `json:"friends"`
	Gone    []string          `json:"gone,omitempty"` // removed here
	Kept    []string          `json:"kept,omitempty"` // "who|whom": who removed whom, and the answer here was to keep it
}

// News is what a device tells another one about the rest.
type News struct {
	Friends []Friend `json:"friends,omitempty"`
	Gone    []string `json:"gone,omitempty"`
}

const maxFriends = 60

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func without(l []string, s string) []string {
	var out []string
	for _, x := range l {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}

func (b *Book) copy() Book {
	n := Book{Me: b.Me, Friends: map[string]Friend{}, Gone: append([]string(nil), b.Gone...), Kept: append([]string(nil), b.Kept...)}
	for k, v := range b.Friends {
		n.Friends[k] = v
	}
	return n
}

// news leaves out everything that isn't certain.
func (b *Book) news() *News {
	n := &News{Gone: b.Gone}
	for _, f := range b.Friends {
		if f.sure() {
			n.Friends = append(n.Friends, Friend{Name: f.Name, OS: f.OS, Kind: f.Kind, Cert: f.Cert})
		}
	}
	sort.Slice(n.Friends, func(i, j int) bool { return string(n.Friends[i].Cert) < string(n.Friends[j].Cert) })
	return n
}

// digest lets the other device see at a glance whether there is anything new.
func (n *News) digest() string {
	h := sha256.New()
	for _, f := range n.Friends {
		h.Write([]byte(Fingerprint(f.Cert)))
	}
	g := append([]string(nil), n.Gone...)
	sort.Strings(g)
	h.Write([]byte("|" + strings.Join(g, ",")))
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func publicKey(cert []byte) (*ecdsa.PublicKey, error) {
	c, err := x509.ParseCertificate(cert)
	if err != nil {
		return nil, err
	}
	k, ok := c.PublicKey.(*ecdsa.PublicKey)
	if !ok || k.Curve.Params().BitSize != 256 {
		return nil, errors.New("unexpected key")
	}
	return k, nil
}

// learn takes in what one of my devices says about others. Nobody gets in that way: a new
// device waits for a yes here, and so does the removal of one that is already in. While a
// removal waits, the device is paused, so a lost one is shut out at once.
func (b *Book) learn(n *News, by, me string) (changed bool) {
	if n == nil || len(n.Friends) > maxFriends || len(n.Gone) > 1000 {
		return false
	}
	for _, k := range append([]string(nil), b.Kept...) { // it took that removal back, so a later one is a new question
		if who, whom, _ := strings.Cut(k, "|"); who == by && !has(n.Gone, whom) {
			b.Kept = without(b.Kept, k)
			changed = true
		}
	}
	for _, f := range n.Friends {
		id := Fingerprint(f.Cert)
		if _, known := b.Friends[id]; known || id == me || has(b.Gone, id) || len(b.Friends) >= maxFriends {
			continue
		}
		if _, err := publicKey(f.Cert); err != nil {
			continue
		}
		b.Friends[id] = Friend{Name: shortName(f.Name), OS: osLabel(f.OS), Kind: kindLabel(f.Kind), Cert: f.Cert, Ask: true, By: by}
		changed = true
	}
	for _, id := range n.Gone {
		f, known := b.Friends[id]
		if !known || id == by || has(b.Kept, by+"|"+id) {
			continue
		}
		if f.Ask { // never approved, so there is nothing to ask
			delete(b.Friends, id)
			changed = true
		} else if f.Out == "" {
			f.Out = by
			b.Friends[id] = f
			changed = true
		}
	}
	return changed
}

func (b *Book) sure(id string) bool { f, ok := b.Friends[id]; return ok && f.sure() }

// welcome puts in a device that was paired by hand.
func (b *Book) welcome(id string, f Friend, n *News, me string) {
	first := true
	for _, x := range b.Friends {
		first = first && !x.sure()
	}
	b.Friends[id] = f
	b.Gone = without(b.Gone, id)
	for _, k := range append([]string(nil), b.Kept...) {
		if strings.HasSuffix(k, "|"+id) || strings.HasPrefix(k, id+"|") {
			b.Kept = without(b.Kept, k)
		}
	}
	b.learn(n, id, me)
	if !first {
		return
	}
	for k, x := range b.Friends { // the first device to be paired here vouches for the ones it brings along
		if x.Ask && x.By == id {
			x.Ask, x.By = false, ""
			b.Friends[k] = x
		}
	}
}

// undo takes back a pairing that failed at the last moment, and nothing else that happened since.
func (b *Book) undo(before Book, id string) {
	for k, f := range b.Friends {
		if _, old := before.Friends[k]; !old && (k == id || f.By == id || f.By == "") {
			delete(b.Friends, k)
		} else if old && f.Out == id && before.Friends[k].Out == "" {
			f.Out = ""
			b.Friends[k] = f
		}
	}
	if f, old := before.Friends[id]; old {
		b.Friends[id] = f
	}
	if has(before.Gone, id) && !has(b.Gone, id) {
		b.Gone = append(b.Gone, id)
	}
	for _, k := range before.Kept {
		if (strings.HasSuffix(k, "|"+id) || strings.HasPrefix(k, id+"|")) && !has(b.Kept, k) {
			b.Kept = append(b.Kept, k)
		}
	}
}

// remove takes a device out, with everything it brought in that nobody approved.
func (b *Book) remove(id string) {
	out := []string{id}
	for k, f := range b.Friends {
		if f.Ask && f.By == id {
			out = append(out, k)
		}
	}
	for _, k := range out {
		delete(b.Friends, k)
		if !has(b.Gone, k) {
			b.Gone = append(b.Gone, k)
		}
	}
	for k, f := range b.Friends { // what a removed device said about others no longer counts
		if f.Out == id {
			f.Out = ""
			b.Friends[k] = f
		}
	}
	if len(b.Gone) > 500 {
		b.Gone = b.Gone[len(b.Gone)-500:]
	}
}

func (e *Engine) loadBook() Book {
	b := Book{}
	if x, err := readSecret(filepath.Join(e.dir, "book.json"), e.vault); err == nil {
		_ = json.Unmarshal(x, &b)
	}
	if b.Friends == nil || b.Me != "" && b.Me != e.fp { // with a new key of its own, nobody knows this device any more
		b = Book{Friends: map[string]Friend{}}
	}
	for id, f := range b.Friends {
		if Fingerprint(f.Cert) != id {
			delete(b.Friends, id)
		}
	}
	return b
}

// saveBook is called with e.mu held.
func (e *Engine) saveBook() error {
	e.book.Me = e.fp
	x, err := json.Marshal(e.book)
	if err != nil {
		return err
	}
	return writeSecret(filepath.Join(e.dir, "book.json"), x, e.vault)
}

// pairKey is the key that only this device and one other can work out, each from its own
// private key and the other's public one. e.mu must be held.
func (e *Engine) pairKey(id string) string {
	if k := e.keys[id]; k != "" {
		return k
	}
	f, ok := e.book.Friends[id]
	mine, ok2 := e.cert.PrivateKey.(*ecdsa.PrivateKey)
	if !ok || !ok2 {
		return ""
	}
	theirs, err := publicKey(f.Cert)
	if err != nil {
		return ""
	}
	a, err1 := mine.ECDH()
	b, err2 := theirs.ECDH()
	if err1 != nil || err2 != nil {
		return ""
	}
	s, err := a.ECDH(b)
	if err != nil {
		return ""
	}
	lo, hi := e.fp, id
	if hi < lo {
		lo, hi = hi, lo
	}
	m := hmac.New(sha256.New, []byte("wifihole-3-pair"))
	m.Write(s)
	m.Write([]byte(lo + hi))
	k := hex.EncodeToString(m.Sum(nil))
	e.keys[id] = k
	return k
}

func derive(key string, parts ...string) []byte {
	k, _ := hex.DecodeString(key)
	m := hmac.New(sha256.New, k)
	m.Write([]byte(strings.Join(parts, "|")))
	return m.Sum(nil)
}

// absorb takes in what a device that I trust says about the others.
func (e *Engine) absorb(n *News, by string) {
	if n == nil {
		return
	}
	e.mu.Lock()
	if !e.book.sure(by) {
		e.mu.Unlock()
		return
	}
	e.heard[by] = n.digest()
	changed := e.book.learn(n, by, e.fp)
	if changed {
		_ = e.saveBook()
	}
	e.mu.Unlock()
	if changed {
		e.cut()
		e.tune()
		e.sendDevices()
	}
}

// tell passes news to every device that is here. Those that aren't hear it later.
func (e *Engine) tell() {
	e.mu.Lock()
	var l []Peer
	for _, p := range e.peers {
		if e.book.sure(p.ID) {
			l = append(l, *p)
		}
	}
	e.mu.Unlock()
	for _, p := range l {
		go e.syncWith(p)
	}
}

// Approve is a yes: to a device that another one brought in, or to keeping one that was
// removed elsewhere.
func (e *Engine) Approve(id string) error {
	e.mu.Lock()
	f, ok := e.book.Friends[id]
	if !ok || f.sure() {
		e.mu.Unlock()
		return nil
	}
	if f.Out != "" {
		e.book.Kept = append(e.book.Kept, f.Out+"|"+id)
	}
	f.Ask, f.Out = false, ""
	e.book.Friends[id] = f
	err := e.saveBook()
	e.mu.Unlock()
	e.sendDevices()
	e.hurry(quickTime)
	e.tell()
	return err
}

// Remove shuts a device out of this one at once. The others are told, pause it, and ask.
func (e *Engine) Remove(id string) error {
	e.mu.Lock()
	if _, ok := e.book.Friends[id]; !ok {
		e.mu.Unlock()
		return nil
	}
	e.book.remove(id)
	for k := range e.keys {
		if _, ok := e.book.Friends[k]; !ok {
			delete(e.keys, k)
		}
	}
	for k := range e.known {
		if _, ok := e.book.Friends[k]; !ok {
			delete(e.known, k)
		}
	}
	for k := range e.heard {
		if _, ok := e.book.Friends[k]; !ok {
			delete(e.heard, k)
		}
	}
	for k := range e.peers {
		if _, ok := e.book.Friends[k]; !ok {
			delete(e.peers, k)
		}
	}
	err := e.saveBook()
	e.mu.Unlock()
	e.cut()
	e.tune()
	e.sendDevices()
	e.tell()
	return err
}

// Leave forgets every device and starts over as a new one.
func (e *Engine) Leave() error {
	_ = os.Remove(filepath.Join(e.dir, identityFile))
	c, err := loadIdentity(e.dir, e.vault)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.book = Book{Friends: map[string]Friend{}}
	e.cert, e.fp = c, Fingerprint(c.Certificate[0])
	e.peers, e.keys, e.known, e.heard = map[string]*Peer{}, map[string]string{}, map[string]*net.UDPAddr{}, map[string]string{}
	err = e.saveBook()
	e.mu.Unlock()
	e.cut()
	e.tune()
	e.sendDevices()
	return err
}

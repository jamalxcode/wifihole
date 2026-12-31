package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Circle is the set of devices one person owns. Holding its key is what makes a device
// "mine": it is handed over once, when pairing, and used for everything after that.
type Circle struct {
	Epoch   int               `json:"epoch"` // goes up each time a device is removed
	Key     string            `json:"key"`
	Old     []string          `json:"old,omitempty"` // earlier keys, to reach devices that were off when one was removed
	Members map[string]Member `json:"members"`       // by fingerprint, this device included
	Removed []string          `json:"removed,omitempty"`
}

type Member struct {
	Name string `json:"name"`
	OS   string `json:"os"`
	Kind string `json:"kind,omitempty"` // laptop, desktop, phone, tablet; empty from version 2.1 and older
}

const maxOld = 8

func (c *Circle) copy() *Circle {
	n := *c
	n.Old = append([]string(nil), c.Old...)
	n.Removed = append([]string(nil), c.Removed...)
	n.Members = map[string]Member{}
	for k, v := range c.Members {
		n.Members[k] = v
	}
	return &n
}

func (c *Circle) has(fp string) bool { _, ok := c.Members[fp]; return ok }

// paired says whether there is anybody else in it.
func (c *Circle) paired() bool { return c != nil && len(c.Members) > 1 }

func (c *Circle) gone(fp string) bool { return has(c.Removed, fp) }

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (c *Circle) keys() []string {
	if c == nil {
		return nil
	}
	return append([]string{c.Key}, c.Old...)
}

// digest lets two devices see at a glance whether they agree on who belongs.
func (c *Circle) digest() string {
	m := make([]string, 0, len(c.Members))
	for k := range c.Members {
		m = append(m, k)
	}
	sort.Strings(m)
	r := append([]string(nil), c.Removed...)
	sort.Strings(r)
	h := sha256.Sum256([]byte(strconv.Itoa(c.Epoch) + "|" + c.Key + "|" + strings.Join(m, ",") + "|" + strings.Join(r, ",")))
	return hex.EncodeToString(h[:8])
}

func (c *Circle) remember(key string) {
	if key == c.Key || has(c.Old, key) || len(key) != 64 {
		return
	}
	c.Old = append([]string{key}, c.Old...)
	if len(c.Old) > maxOld {
		c.Old = c.Old[:maxOld]
	}
}

func (c *Circle) valid() bool {
	return c != nil && len(c.Key) == 64 && len(c.Members) <= 200 && len(c.Removed) <= 1000 && len(c.Old) <= maxOld
}

// merge combines what two devices know. The newer key wins; a removal always wins.
func (c *Circle) merge(o *Circle) bool {
	before := c.digest()
	if o.Epoch > c.Epoch || o.Epoch == c.Epoch && o.Key > c.Key {
		old := c.Key
		c.Epoch, c.Key = o.Epoch, o.Key
		c.remember(old)
	} else {
		c.remember(o.Key)
	}
	for i := len(o.Old) - 1; i >= 0; i-- {
		c.remember(o.Old[i])
	}
	for _, r := range o.Removed {
		if !has(c.Removed, r) {
			c.Removed = append(c.Removed, r)
		}
	}
	for k, m := range o.Members {
		if _, ok := c.Members[k]; !ok && len(k) == 64 {
			c.Members[k] = Member{shortName(m.Name), osLabel(m.OS), kindLabel(m.Kind)}
		}
	}
	for _, r := range c.Removed {
		delete(c.Members, r)
	}
	return before != c.digest()
}

func derive(key string, parts ...string) []byte {
	k, _ := hex.DecodeString(key)
	m := hmac.New(sha256.New, k)
	m.Write([]byte(strings.Join(parts, "|")))
	return m.Sum(nil)
}

// seal hides an announcement. Every packet is the same size and looks random, so somebody
// else on the Wi-Fi can't read the name or tell that it is the same device as yesterday.
func seal(key string, plain []byte) []byte {
	for len(plain) < 512 || len(plain)%128 != 0 {
		plain = append(plain, ' ')
	}
	b, _ := aes.NewCipher(derive(key, "beacon"))
	g, _ := cipher.NewGCM(b)
	n := random(12)
	return g.Seal(n, n, plain, nil)
}

func unseal(key string, p []byte) ([]byte, error) {
	if len(p) < 28 {
		return nil, errors.New("short")
	}
	b, err := aes.NewCipher(derive(key, "beacon"))
	if err != nil {
		return nil, err
	}
	g, _ := cipher.NewGCM(b)
	return g.Open(nil, p[:12], p[12:], nil)
}

func loadCircle(dir string) *Circle {
	b, err := os.ReadFile(filepath.Join(dir, "devices.json"))
	if err != nil {
		return nil
	}
	var c Circle
	if json.Unmarshal(b, &c) != nil || !c.valid() {
		return nil
	}
	if c.Members == nil {
		c.Members = map[string]Member{}
	}
	return &c
}

// saveCircle is called with e.mu held.
func (e *Engine) saveCircle() error {
	p := filepath.Join(e.dir, "devices.json")
	if e.circle == nil {
		_ = os.Remove(p)
		return nil
	}
	b, err := json.MarshalIndent(e.circle, "", " ")
	if err != nil {
		return err
	}
	return writeAtomic(p, b)
}

func (e *Engine) circleCopy() *Circle {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.circle == nil {
		return nil
	}
	return e.circle.copy()
}

// absorb takes in what another of my devices knows.
func (e *Engine) absorb(o *Circle) {
	if !o.valid() {
		return
	}
	e.mu.Lock()
	if e.circle == nil {
		e.mu.Unlock()
		return
	}
	changed := e.circle.merge(o)
	out := e.circle.gone(e.fp)
	if changed && !out {
		_ = e.saveCircle()
	}
	e.mu.Unlock()
	if out {
		_ = e.Leave()
		return
	}
	if changed {
		e.sendDevices()
	}
}

// admit decides whether the device at the other end of a connection is one of mine.
// proof ties the key to both certificates, so it is useless on any other connection.
func (e *Engine) admit(fp, key string, m message, role, client, server string) bool {
	if !hmac.Equal([]byte(m.Proof), []byte(hex.EncodeToString(derive(key, "member", role, client, server)))) {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.circle == nil || e.circle.gone(fp) {
		return false
	}
	if _, ok := e.circle.Members[fp]; ok {
		return true
	}
	if key != e.circle.Key { // a key that was retired can't bring in new devices
		return false
	}
	e.circle.Members[fp] = Member{shortName(m.Name), osLabel(m.OS), kindLabel(m.Kind)}
	_ = e.saveCircle()
	return true
}

// Remove drops a device and changes the key, so even a stolen device can't get back in.
func (e *Engine) Remove(fp string) error {
	e.mu.Lock()
	if e.circle == nil || fp == e.fp {
		e.mu.Unlock()
		return nil
	}
	if len(e.circle.Members) <= 2 && e.circle.has(fp) {
		// It was the only other device. Without a circle nothing can get in, and either side
		// can simply pair again.
		e.circle = nil
		e.peers = map[string]*Peer{}
		err := e.saveCircle()
		e.mu.Unlock()
		e.sendDevices()
		return err
	}
	old := e.circle.Key
	e.circle.Epoch++
	e.circle.Key = hex.EncodeToString(random(32))
	e.circle.remember(old)
	delete(e.circle.Members, fp)
	if !has(e.circle.Removed, fp) {
		e.circle.Removed = append(e.circle.Removed, fp)
	}
	delete(e.peers, fp)
	err := e.saveCircle()
	var tell []Peer
	for _, p := range e.peers {
		tell = append(tell, *p)
	}
	e.mu.Unlock()
	e.sendDevices()
	for _, p := range tell {
		go e.syncWith(p)
	}
	return err
}

// Leave forgets every paired device and starts over with a new identity.
func (e *Engine) Leave() error {
	_ = os.Remove(filepath.Join(e.dir, "identity.pem"))
	_ = os.Remove(filepath.Join(e.dir, "identity.txt"))
	c, err := loadIdentity(e.dir)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.circle, e.cert, e.fp = nil, c, Fingerprint(c.Certificate[0])
	e.peers = map[string]*Peer{}
	err = e.saveCircle()
	e.mu.Unlock()
	e.sendDevices()
	return err
}

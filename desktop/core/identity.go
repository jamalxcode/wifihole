package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Settings live in a plain file next to the identity.
type Settings struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
	NoMenu bool   `json:"noMenu"` // right-click menu switched off

	Lang    string `json:"lang,omitempty"`    // en or ar; empty follows the system
	Quiet   bool   `json:"quiet,omitempty"`   // no sound when files arrive
	Learned bool   `json:"learned,omitempty"` // the hint isn't needed any more
}

func Fingerprint(der []byte) string {
	h := sha256.Sum256(der)
	return hex.EncodeToString(h[:])
}

// loadIdentity returns this device's self-made certificate, creating it on first run.
// It carries no personal information: the subject is always just "wifihole".
func loadIdentity(dir string, v Vault) (tls.Certificate, error) {
	path := filepath.Join(dir, "identity.pem")
	if b, err := readSecret(path, v); err == nil {
		if c, err := tls.X509KeyPair(b, b); err == nil {
			return c, nil
		}
	}
	if c, ok := oldPhoneIdentity(dir, path, v); ok {
		return c, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	tpl := &x509.Certificate{
		SerialNumber: serial.Add(serial, big.NewInt(1)),
		Subject:      pkix.Name{CommonName: "wifihole"},
		NotBefore:    time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2049, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	out := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb})...)
	if err := writeSecret(path, out, v); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(out, out)
}

// oldPhoneIdentity converts the file that version 2.0 for Android used.
func oldPhoneIdentity(dir, path string, v Vault) (tls.Certificate, bool) {
	old := filepath.Join(dir, "identity.txt")
	b, err := os.ReadFile(old)
	if err != nil {
		return tls.Certificate{}, false
	}
	l := strings.Fields(string(b))
	if len(l) != 2 {
		return tls.Certificate{}, false
	}
	c, e1 := base64.StdEncoding.DecodeString(l[0])
	k, e2 := base64.StdEncoding.DecodeString(l[1])
	out := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k})...)
	pair, err := tls.X509KeyPair(out, out)
	if e1 != nil || e2 != nil || err != nil || writeSecret(path, out, v) != nil {
		return tls.Certificate{}, false
	}
	_ = os.Remove(old)
	return pair, true
}

func loadSettings(dir string) Settings {
	var s Settings
	if b, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func saveSettings(dir string, s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, "settings.json"), b)
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync() // a power cut must not leave an empty file, or the pairing would be lost
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return rename(tmp, path)
}

// rename tries for a few seconds, because virus scanners on Windows briefly lock new files.
func rename(from, to string) error {
	var err error
	for i := 0; i < 20; i++ {
		if err = os.Rename(from, to); err == nil || !os.IsPermission(err) && runtime.GOOS != "windows" {
			return err
		}
		if _, gone := os.Stat(from); gone != nil {
			return err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return err
}

// tlsConfig: TLS 1.3 only, both sides must present a certificate. There is no certificate
// authority on a home network, so instead of a chain the caller pins the fingerprint.
func tlsConfig(c tls.Certificate) *tls.Config {
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		Certificates:           []tls.Certificate{c},
		GetClientCertificate:   func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &c, nil },
		ClientAuth:             tls.RequireAnyClientCert,
		InsecureSkipVerify:     true, // replaced by the fingerprint check in peerFingerprint
		SessionTicketsDisabled: true,
	}
}

func peerFingerprint(c *tls.Conn) (string, error) {
	certs := c.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return "", errors.New("no certificate")
	}
	return Fingerprint(certs[0].Raw), nil
}

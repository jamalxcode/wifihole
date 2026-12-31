package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSameVersionEverywhere(t *testing.T) {
	for f, want := range map[string]string{"../wails.json": `"productVersion": "` + Version + `"`, "../../android/app/build.gradle": "versionName '" + Version + "'"} {
		if b, err := os.ReadFile(f); err != nil || !strings.Contains(string(b), want) {
			t.Error(f, "doesn't say", Version)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, x := range []struct {
		a, b string
		want bool
	}{{"2.10.0", "2.9.9", true}, {"2.4.0", "2.4.0", false}, {"2.3.9", "2.4.0", false}, {"3", "2.9.9", true}, {"", "2.4.0", false}, {"x.y", "2.0", false}} {
		if Newer(x.a, x.b) != x.want {
			t.Error(x)
		}
	}
}

func TestUpdate(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	_, stranger, _ := ed25519.GenerateKey(nil)
	app := bytes.Repeat([]byte("new app "), 100000)
	sum := sha256.Sum256(app)
	commit := strings.Repeat("ab", 20)
	news := func(v string) News {
		return News{Version: v, Commit: commit, Notes: "Better", Files: map[string]File{runtime.GOOS: {"Wifihole-test.bin", hex.EncodeToString(sum[:]), int64(len(app))}}}
	}
	var list, file []byte
	asked := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.UserAgent() + " " + r.URL.String()
		switch r.URL.Path {
		case "/downloads/update.json":
			_, _ = w.Write(list)
		case "/" + commit + "/Wifihole-test.bin":
			_, _ = w.Write(file)
		default:
			http.Redirect(w, r, "/downloads/update.json", http.StatusFound)
		}
	}))
	defer s.Close()
	defer func(a, b string) { site, PublicKey = a, b }(site, PublicKey)
	site, PublicKey = s.URL+"/", base64.StdEncoding.EncodeToString(pub)
	to := filepath.Join(t.TempDir(), "new")

	list, _ = Sign(news("99.0.0"), key)
	n, err := Check()
	if err != nil || n == nil || n.Version != "99.0.0" {
		t.Fatal(n, err)
	}
	if asked != "Wifihole /downloads/update.json" {
		t.Error("said more than it should:", asked)
	}
	file = app
	last := 0
	if err := n.Download(to, func(p int) { last = p }); err != nil || last != 100 {
		t.Fatal(err, last)
	}
	if b, _ := os.ReadFile(to); !bytes.Equal(b, app) {
		t.Error("not the same file")
	}
	for name, bad := range map[string][]byte{"changed": append([]byte("X"), app[1:]...), "short": app[:1000], "long": append(append([]byte{}, app...), 1), "empty": {}} {
		file = bad
		if n.Download(to, nil) == nil {
			t.Error("took a file that was", name)
		}
		if _, err := os.Stat(to); err == nil {
			t.Error("left a file behind that was", name)
		}
	}
	for _, v := range []string{Version, "1.0.0", ""} {
		list, _ = Sign(news(v), key)
		if n, err := Check(); n != nil || err != nil {
			t.Error("went to", v, n, err)
		}
	}
	list, _ = Sign(news("99.0.0"), stranger)
	if n, err := Check(); n != nil || err == nil {
		t.Error("believed a stranger")
	}
	good, _ := Sign(news("99.0.0"), key)
	for _, b := range [][]byte{nil, []byte("{}"), []byte("<html>"), bytes.Replace(good, []byte(`"news": "e`), []byte(`"news": "f`), 1)} {
		list = b
		if n, err := Check(); n != nil || err == nil {
			t.Error("believed", string(b))
		}
	}
	s.Close()
	if _, err := Check(); err != errReach {
		t.Error(err)
	}
}

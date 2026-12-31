// Command release writes update2.json for the downloads branch, signed with the owner's key.
//
//	release key FILE                              makes a new key and prints the public half
//	release FILE FOLDER NOTES                     signs the installers in FOLDER; NOTES is a file with a line in English and one in Arabic
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"wifihole/update"
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func main() {
	a := os.Args[1:]
	if len(a) == 2 && a[0] == "key" {
		if _, err := os.Stat(a[1]); err == nil {
			must(fmt.Errorf("%s exists already", a[1]))
		}
		pub, key, err := ed25519.GenerateKey(nil)
		must(err)
		must(os.WriteFile(a[1], []byte(base64.StdEncoding.EncodeToString(key.Seed())+"\n"), 0o600))
		fmt.Println(base64.StdEncoding.EncodeToString(pub))
		return
	}
	if len(a) != 3 {
		must(fmt.Errorf("see the comment at the top of this file"))
	}
	b, err := os.ReadFile(a[0])
	must(err)
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	must(err)
	key := ed25519.NewKeyFromSeed(seed)
	if base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)) != update.PublicKey {
		must(fmt.Errorf("this is not the key that the app trusts"))
	}
	t, err := os.ReadFile(a[2])
	must(err)
	line := func(i int) string {
		if l := strings.Split(string(t), "\n"); i < len(l) {
			return strings.TrimSpace(l[i])
		}
		return ""
	}
	n := update.News{Version: update.Version, Notes: line(0), NotesAr: line(1), Files: map[string]update.File{}}
	for system, name := range map[string]string{"darwin": "Wifihole-mac.zip", "windows": "Wifihole-windows.exe", "android": "Wifihole-android.apk"} {
		b, err := os.ReadFile(filepath.Join(a[1], name))
		must(err)
		h := sha256.Sum256(b)
		n.Files[system] = update.File{Name: name, SHA256: hex.EncodeToString(h[:]), Size: int64(len(b))}
	}
	out, err := update.Sign(n, key)
	must(err)
	must(os.WriteFile(filepath.Join(a[1], "update2.json"), append(out, '\n'), 0o644))
}

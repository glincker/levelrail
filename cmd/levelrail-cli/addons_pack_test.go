package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/addons"
)

func TestAddonsPackSignRefusesOpenKeyFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits only")
	}
	dir := t.TempDir()
	_, priv, _ := ed25519.GenerateKey(nil)
	key := filepath.Join(dir, "k")
	if err := os.WriteFile(key, []byte(base64.StdEncoding.EncodeToString(priv.Seed())), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(key, 0o644); err != nil { //nolint:gosec // the test needs an open mode
		t.Fatal(err)
	}
	pack := filepath.Join(dir, "x.pack.json")
	if err := os.WriteFile(pack, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if c := runAddonsPack("lr", []string{"sign", "--key-file", key, "--publisher-key-id", "k1", pack}, &out, &errb); c == exitOK {
		t.Fatal("open key file accepted")
	}
	if !strings.Contains(errb.String()+out.String(), "accessible to other users") {
		t.Fatalf("message: %s %s", errb.String(), out.String())
	}
}

func TestAddonsPackSignThenVerify(t *testing.T) {
	dir := t.TempDir()
	pub, priv, _ := ed25519.GenerateKey(nil)
	otherPub, _, _ := ed25519.GenerateKey(nil)
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	key := write("k", base64.StdEncoding.EncodeToString(priv.Seed()))
	good := write("good.pub", base64.StdEncoding.EncodeToString(pub))
	bad := write("bad.pub", base64.StdEncoding.EncodeToString(otherPub))
	body := []byte("{}")
	sum := sha256.Sum256(body)
	man := []byte(fmt.Sprintf("api_version: 1\nid: lang-xx\nkind: language\nversion: 1.0.0\nmin_levelrail: 1.5.15\npublisher: levelrail\nentry: { locale: xx, dir: ltr }\nfiles:\n  - { path: a.json, sha256: \"%s\", size: 2 }\n", hex.EncodeToString(sum[:])))
	raw, err := addons.EncodePack(addons.Package{ManifestRaw: man, Files: map[string][]byte{"a.json": body}})
	if err != nil {
		t.Fatal(err)
	}
	pack := write("x.pack.json", string(raw))
	var out, errb bytes.Buffer
	if c := runAddonsPack("lr", []string{"verify", "--trusted-root", good, pack}, &out, &errb); c == exitOK {
		t.Fatal("unsigned pack verified")
	}
	if c := runAddonsPack("lr", []string{"sign", pack, "--key-file", key, "--publisher-key-id", "k1"}, &out, &errb); c != exitOK {
		t.Fatalf("sign: %d %s", c, errb.String())
	}
	if c := runAddonsPack("lr", []string{"verify", "--trusted-root", good, pack}, &out, &errb); c != exitOK {
		t.Fatalf("verify: %d %s", c, errb.String())
	}
	if c := runAddonsPack("lr", []string{"verify", "--trusted-root", bad, pack}, &out, &errb); c == exitOK {
		t.Fatal("wrong root verified")
	}
}

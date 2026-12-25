package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/plugin"
)

func devRun(args ...string) (int, string) {
	var out, errOut bytes.Buffer
	code := run("levelrail-cli-test", append([]string{"plugins", "dev"}, args...), &out, &errOut, envMap())
	return code, out.String() + errOut.String()
}

func devOK(t *testing.T, args ...string) string {
	t.Helper()
	code, out := devRun(args...)
	if code != exitOK {
		t.Fatalf("%v exit = %d: %s", args, code, out)
	}
	return out
}

func pinImage(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path) //nolint:gosec // G304: a file in the test temp folder
	if err != nil {
		t.Fatal(err)
	}
	pinned := strings.Replace(string(raw), plugin.PlaceholderDigest, "sha256:"+strings.Repeat("a", 64), 1)
	if err := os.WriteFile(path, []byte(pinned), 0o600); err != nil { //nolint:gosec // G703: a file in the test temp folder
		t.Fatal(err)
	}
}

func TestPluginsDevInitValidates(t *testing.T) {
	for _, kind := range []string{plugin.KindNotificationChannel, plugin.KindDNSProvider, plugin.KindPanelProvider, plugin.KindCloudProvider} {
		dir := filepath.Join(t.TempDir(), "p")
		devOK(t, "init", "my-plugin", "--kind", kind, "--dir", dir)
		devOK(t, "validate", filepath.Join(dir, pluginManifestFile))
		if code, _ := devRun("init", "my-plugin", "--kind", kind, "--dir", dir); code == exitOK {
			t.Fatalf("%s: init overwrote an existing folder", kind)
		}
	}
}

func TestPluginsDevPublishRoundTrip(t *testing.T) {
	dir := t.TempDir()
	devOK(t, "init", "my-plugin", "--kind", plugin.KindNotificationChannel, "--dir", dir)
	man := filepath.Join(dir, pluginManifestFile)
	keyFile := filepath.Join(dir, "publisher.key")
	rootFile := filepath.Join(dir, "root.key")
	sig := filepath.Join(dir, pluginSignatureFile)

	var keys, root devKeyResult
	var transcript strings.Builder
	for path, into := range map[string]*devKeyResult{keyFile: &keys, rootFile: &root} {
		out := devOK(t, "keygen", "--out", path, "--json")
		transcript.WriteString(out)
		if err := json.Unmarshal([]byte(out), into); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %04o", info.Mode().Perm())
	}
	if code, _ := devRun("keygen", "--out", keyFile); code == exitOK {
		t.Fatal("keygen overwrote a key")
	}
	if code, _ := devRun("sign", man, "--key", keyFile); code == exitOK {
		t.Fatal("a placeholder digest was signed")
	}
	pinImage(t, man)
	transcript.WriteString(devOK(t, "sign", man, "--key", keyFile, "--out", sig, "--json"))
	transcript.WriteString(devOK(t, "verify", man, "--public-key", keys.PublicKey))

	draft, index := filepath.Join(dir, "draft.json"), filepath.Join(dir, "index.json")
	devOK(t, "index", "build", "--out", draft)
	devOK(t, "index", "add", draft, "--manifest", man, "--signature", sig, "--public-key", keys.PublicKey, "--manifest-url", "https://plugins.example.com/plugin.yaml")
	transcript.WriteString(devOK(t, "index", "sign", draft, "--key", rootFile, "--out", index))
	devOK(t, "index", "sign", draft, "--key", rootFile, "--out", index)

	rootPub, err := base64.StdEncoding.DecodeString(root.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(index) //nolint:gosec // G304: a file in the test temp folder
	if err != nil {
		t.Fatal(err)
	}
	idx, _, err := plugin.ParseIndex(raw, ed25519.PublicKey(rootPub))
	if err != nil || len(idx.Plugins) != 1 || idx.Sequence != 2 {
		t.Fatalf("marketplace parser: %v %+v", err, idx)
	}

	_, mistake := devRun("validate", keyFile)
	transcript.WriteString(mistake)
	if code, _ := devRun("sign", man, "--key", keyFile, "--out", rootFile); code == exitOK {
		t.Fatal("sign replaced a key file with a signature")
	}

	for _, path := range []string{keyFile, rootFile} {
		secret, err := os.ReadFile(path) //nolint:gosec // G304: a file in the test temp folder
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(transcript.String(), strings.TrimSpace(string(secret))) {
			t.Fatal("a private key appeared in output")
		}
	}

	changed, err := os.ReadFile(man) //nolint:gosec // G304: a file in the test temp folder
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(man, append(changed, []byte("display_name: Changed\n")...), 0o600); err != nil { //nolint:gosec // G703: a file in the test temp folder
		t.Fatal(err)
	}
	if code, _ := devRun("verify", man, "--public-key", keys.PublicKey); code == exitOK {
		t.Fatal("a changed manifest still verified")
	}
}

func TestPluginsDevValidateListsEveryProblem(t *testing.T) {
	path := filepath.Join(t.TempDir(), pluginManifestFile)
	bad := "api_version: 1\nname: Bad\nversion: 1\nkind: notification_channel\npublisher: x\nimage: example.com/p:latest\nabilities: [root]\noutbound_hosts: [\"https://x\"]\n"
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"plugins", "dev", "validate", path, "--json"}, &stdout, &stderr, envMap())
	out := stdout.String()
	var rep plugin.ManifestReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil || code != exitValidation || rep.Valid {
		t.Fatalf("exit %d, %v: %s", code, err, out)
	}
	got := map[string]bool{}
	for _, p := range rep.Problems {
		got[p.Field] = true
	}
	for _, f := range []string{"name", "image", "abilities", "outbound_hosts"} {
		if !got[f] {
			t.Errorf("no problem for %s: %+v", f, rep.Problems)
		}
	}
}

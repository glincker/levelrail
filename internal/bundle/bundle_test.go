package bundle

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// A flipped byte in an image file must fail install.sh before any docker call.
func TestInstallVerifyFailsBeforeDockerLoad(t *testing.T) {
	if _, err := exec.LookPath("sha256sum"); err != nil {
		t.Skip("sha256sum not available")
	}
	stage := t.TempDir()
	write := func(rel string, b []byte) File {
		p := filepath.Join(stage, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return File{Path: rel, SHA256: sum(b)}
	}
	var files []File
	for _, a := range []string{"amd64", "arm64"} {
		files = append(files, write("bin/"+BinaryAsset(a), []byte("binary-"+a)))
	}
	files = append(files, write(InstallName, []byte("#!/bin/sh\n")), write(ChecksumsName, []byte("x  y\n")))
	img := bytes.Repeat([]byte("IMAGEDATA"), 50)
	imgFile := write("images/amd64-0123456789abcdef.tar", img)
	m := &Manifest{
		Schema: SchemaVersion, Version: "v0.0.1", Arch: []string{"amd64", "arm64"}, Files: files,
		Images: []Image{{
			Ref: "docker.io/library/x:1", Digest: "sha256:" + strings.Repeat("a", 64), Arch: "amd64",
			ID: "sha256:" + strings.Repeat("b", 64), File: imgFile.Path, SHA256: imgFile.SHA256,
		}},
	}
	out := filepath.Join(t.TempDir(), "b.tar")
	if err := WriteTar(out, stage, m); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out) //nolint:gosec // test file
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(raw, []byte("IMAGEDATA"))
	if at < 0 {
		t.Fatal("image payload not found in tar")
	}
	raw[at] ^= 0x01
	if err := os.WriteFile(out, raw, 0o600); err != nil { //nolint:gosec // test temp path
		t.Fatal(err)
	}

	bin := t.TempDir()
	log := filepath.Join(bin, "docker.log")
	fake := "#!/bin/sh\necho \"$@\" >>" + log + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fake), 0o700); err != nil { //nolint:gosec // test shim
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "../../install.sh", "--bundle", out) //nolint:gosec // fixed test script
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	res, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("install accepted a tampered bundle:\n%s", res)
	}
	if !strings.Contains(string(res), "bundle verification failed") {
		t.Fatalf("want a verification failure, got:\n%s", res)
	}
	if b, _ := os.ReadFile(log); len(b) != 0 { //nolint:gosec // test file
		t.Fatalf("docker was called before verification finished: %s", b)
	}
}

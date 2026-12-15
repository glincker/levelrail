package bundle

import (
	"archive/tar"
	"bytes"
	"context"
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
	skipWithoutGNUTools(t)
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

func skipWithoutGNUTools(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("sha256sum"); err != nil {
		t.Skip("sha256sum not available")
	}
	if out, err := exec.Command("tar", "--version").Output(); err != nil || !strings.Contains(string(out), "GNU tar") {
		t.Skip("GNU tar not available")
	}
}

// An unsigned bundle is refused unless its whole-tar sha256 is pinned, and a
// host pinned to signed releases refuses it even then. Nothing reaches docker.
func TestUnsignedBundleNeedsSHAPin(t *testing.T) {
	skipWithoutGNUTools(t)
	if os.Geteuid() == 0 {
		t.Skip("would continue into a real install as root")
	}
	stage := t.TempDir()
	var files []File
	var sums strings.Builder
	put := func(rel string, b []byte) {
		p := filepath.Join(stage, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		files = append(files, File{Path: rel, SHA256: sum(b)})
	}
	for _, a := range []string{"amd64", "arm64"} {
		b := []byte("binary-" + a)
		put("bin/"+BinaryAsset(a), b)
		sums.WriteString(sum(b) + "  " + BinaryAsset(a) + "\n")
	}
	inst := []byte("#!/bin/sh\n")
	put(InstallName, inst)
	sums.WriteString(sum(inst) + "  " + InstallName + "\n")
	put(ChecksumsName, []byte(sums.String()))
	m := &Manifest{Schema: SchemaVersion, Version: "v0.0.1", Arch: []string{"amd64", "arm64"}, Files: files}
	out := filepath.Join(t.TempDir(), "b.tar")
	if err := WriteTar(out, stage, m); err != nil {
		t.Fatal(err)
	}
	tarSum, err := HashFile(out)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	dockerLog := filepath.Join(bin, "docker.log")
	shim := "#!/bin/sh\necho \"$@\" >>" + dockerLog + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(shim), 0o700); err != nil { //nolint:gosec // test shim
		t.Fatal(err)
	}
	data := t.TempDir()
	run := func(args ...string) (string, error) {
		cmd := exec.Command("sh", append([]string{"../../install.sh", "--bundle", out}, args...)...) //nolint:gosec // fixed test script
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "LEVELRAIL_DATA_DIR="+data, "APP_INSTALL_VERIFY=auto")
		b, err := cmd.CombinedOutput()
		return string(b), err
	}
	if res, err := run(); err == nil || !strings.Contains(res, "cannot be authenticated") {
		t.Fatalf("unsigned bundle without the pin must be refused, got err=%v:\n%s", err, res)
	}
	if res, _ := run("--bundle-sha256", tarSum); !strings.Contains(res, "Installing because the bundle sha256 matches") || !strings.Contains(res, "verified.") {
		t.Fatalf("a matching pin must get past verification, got:\n%s", res)
	}
	if err := os.WriteFile(filepath.Join(data, "release-signature.pin"), []byte("version=v0.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res, err := run("--bundle-sha256", tarSum); err == nil || !strings.Contains(res, "only accepts signed releases") {
		t.Fatalf("a pinned host must refuse an unsigned bundle even with a sha256 match, got err=%v:\n%s", err, res)
	}
	if b, _ := os.ReadFile(dockerLog); len(b) != 0 { //nolint:gosec // test file
		t.Fatalf("docker was called: %s", b)
	}
}

// An image tar that would tag another name is refused before docker load.
func TestLoadRefusesForeignRepoTag(t *testing.T) {
	dir := t.TempDir()
	writeImageTar := func(name string, tags ...string) {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		mf := `[{"RepoTags":["` + strings.Join(tags, `","`) + `"]}]`
		if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(mf))}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(mf))
		_ = tw.Close()
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeImageTar("evil.tar", "docker.io/library/postgres:16")
	writeImageTar("good.tar", "docker.io/moby/buildkit:v1")
	var calls []string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args[0])
		return []byte(`["sha256:aa"]`), nil
	}
	o := &Opened{Dir: dir, M: &Manifest{Images: []Image{{Ref: "ghcr.io/x/agent:1", Arch: "amd64", File: "evil.tar"}}}}
	if _, err := Load(context.Background(), run, o, "amd64"); err == nil || !strings.Contains(err.Error(), "would tag") {
		t.Fatalf("a foreign RepoTag must be refused, got %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("docker ran before the tag check: %v", calls)
	}
	if err := CheckRepoTags(filepath.Join(dir, "good.tar"), "moby/buildkit:v1"); err != nil {
		t.Fatalf("docker.io spelling of the same ref must pass: %v", err)
	}
}

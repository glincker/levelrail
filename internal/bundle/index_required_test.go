package bundle

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

func signedStage(t *testing.T, version string, withIndex bool, extraImage bool) string {
	t.Helper()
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
	b := []byte("binary")
	put("bin/"+BinaryAsset("amd64"), b)
	sums.WriteString(sum(b) + "  " + BinaryAsset("amd64") + "\n")
	inst := []byte("#!/bin/sh\n")
	put(InstallName, inst)
	sums.WriteString(sum(inst) + "  " + InstallName + "\n")
	put(ChecksumsName, []byte(sums.String()))
	put(SigBundleName, []byte("{}"))
	m := &Manifest{Schema: SchemaVersion, Version: version, Arch: []string{"amd64"}}
	if withIndex {
		put(ImagesIndexName, []byte(`{"schema":1,"version":"`+version+`","images":[]}`))
		put(ImagesIndexSigName, []byte("{}"))
	}
	m.Files = files
	if extraImage {
		img := []byte("image")
		p := filepath.Join(stage, "images", "a.tar")
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, img, 0o600); err != nil {
			t.Fatal(err)
		}
		m.Images = []Image{{Ref: "docker.io/library/x:1", Digest: "sha256:" + strings.Repeat("a", 64), Arch: "amd64",
			ID: "sha256:" + strings.Repeat("b", 64), File: "images/a.tar", SHA256: sum(img)}}
	}
	out := filepath.Join(t.TempDir(), "b.tar")
	if err := WriteTar(out, stage, m); err != nil {
		t.Fatal(err)
	}
	return out
}

func okSigner() selfupgrade.Signer {
	return selfupgrade.Signer{Mode: selfupgrade.VerifyAuto, Run: func(context.Context, string, ...string) ([]byte, error) { return nil, nil }}
}

// A signed bundle of a release that publishes images.json must carry it, and
// images the index does not list need the sha256 pin.
func TestSignedBundleNeedsImageIndex(t *testing.T) {
	lim := Limits{MaxBytes: 1 << 30, MaxFileBytes: 1 << 30, MaxFiles: 1000}
	cases := []struct {
		name, version string
		index, extra  bool
		wantErr       string
	}{
		{"missing index on a new release", "v1.7.5", false, false, "has no images.json"},
		{"missing index on an old release", "v1.7.4", false, false, ""},
		{"uncovered template image without a pin", "v1.7.5", true, true, "not in the signed index"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tarPath := signedStage(t, tc.version, tc.index, tc.extra)
			o, err := Open(context.Background(), tarPath, lim, okSigner(), "")
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("want success, got %v", err)
				}
				o.Close()
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func imageTar(t *testing.T, path string, entries map[string]string, order []string, dupManifest bool) {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, n := range order {
		body := entries[n]
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o600, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	if dupManifest {
		body := entries["manifest.json"]
		_ = tw.WriteHeader(&tar.Header{Name: "./manifest.json", Mode: 0o600, Size: int64(len(body))})
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The config blob is hashed from its bytes and a ./ twin of manifest.json is refused.
func TestImageTarConfigDigestAndManifestVariants(t *testing.T) {
	dir := t.TempDir()
	cfg := `{"os":"linux"}`
	man := `[{"Config":"blobs/sha256/c.json","RepoTags":["x:1"]}]`
	entries := map[string]string{"manifest.json": man, "blobs/sha256/c.json": cfg}
	good := filepath.Join(dir, "good.tar")
	imageTar(t, good, entries, []string{"blobs/sha256/c.json", "manifest.json"}, false)
	got, err := ImageConfigDigest(good)
	if err != nil || got != "sha256:"+sum([]byte(cfg)) {
		t.Fatalf("digest = %q, %v", got, err)
	}
	bad := filepath.Join(dir, "dup.tar")
	imageTar(t, bad, entries, []string{"manifest.json", "blobs/sha256/c.json"}, true)
	if err := CheckRepoTags(bad, "x:1"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("a ./manifest.json twin must be refused, got %v", err)
	}
	idx := &ImagesIndex{Images: []IndexImage{{Ref: "x:1", Arch: "amd64", Config: "sha256:" + strings.Repeat("0", 64)}}}
	if err := checkConfigDigest(idx, Image{Ref: "x:1", Arch: "amd64"}, good); err == nil || !strings.Contains(err.Error(), "pins") {
		t.Fatalf("a config that differs from the signed index must be refused, got %v", err)
	}
}

package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"slices"
	"testing"
)

func saveTar(t *testing.T, manifest string, gzipped bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	var gz *gzip.Writer
	tw := tar.NewWriter(&buf)
	if gzipped {
		gz = gzip.NewWriter(&buf)
		tw = tar.NewWriter(gz)
	}
	if err := tw.WriteHeader(&tar.Header{Name: imageManifestName, Mode: 0o600, Size: int64(len(manifest))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if gz != nil {
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func TestReadImageTags(t *testing.T) {
	for _, gzipped := range []bool{false, true} {
		got, err := readImageTags(bytes.NewReader(saveTar(t, `[{"RepoTags":["web:1","web:1","api:2"]}]`, gzipped)))
		if err != nil || !slices.Equal(got, []string{"web:1", "api:2"}) {
			t.Fatalf("gzipped=%v: %v, %v", gzipped, got, err)
		}
	}
	for name, body := range map[string][]byte{
		"not a tar": []byte("hello"),
		"untagged":  saveTar(t, `[{"RepoTags":null}]`, false),
		"bad ref":   saveTar(t, `[{"RepoTags":["UPPER CASE"]}]`, false),
	} {
		if _, err := readImageTags(bytes.NewReader(body)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

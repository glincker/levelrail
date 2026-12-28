package localbuild

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func tarOf(t *testing.T, entries map[string]string, link string) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for name, body := range entries {
		if err := w.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(body)), Mode: 0o644}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if link != "" {
		if err := w.WriteHeader(&tar.Header{Name: link, Typeflag: tar.TypeSymlink, Linkname: "."}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &b
}

func TestRetagRenamesAndDropsForeignNames(t *testing.T) {
	in := tarOf(t, map[string]string{
		"manifest.json": `[{"Config":"c","RepoTags":["postgres:16"],"repotags":["redis:7"],"Layers":["l"]}]`,
		"repositories":  `{"postgres":{"16":"x"}}`,
	}, "")
	var out bytes.Buffer
	if err := Retag(&out, in, "web:local-1"); err != nil {
		t.Fatal(err)
	}
	r := tar.NewReader(&out)
	var all strings.Builder
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(r)
		all.WriteString(h.Name + " " + string(body) + "\n")
	}
	got := all.String()
	if !strings.Contains(got, "web:local-1") || strings.Contains(got, "postgres") || strings.Contains(got, "redis") {
		t.Fatalf("unexpected output: %s", got)
	}
}

func TestRetagRejects(t *testing.T) {
	ok := `[{"Config":"c","Layers":["l"]}]`
	for name, in := range map[string]*bytes.Buffer{
		"two images":   tarOf(t, map[string]string{"manifest.json": `[{},{}]`}, ""),
		"symlink":      tarOf(t, map[string]string{"manifest.json": ok}, "d"),
		"dotted path":  tarOf(t, map[string]string{"manifest.json": ok, "./x": "y"}, ""),
		"no manifest":  tarOf(t, map[string]string{"x": "y"}, ""),
		"two in index": tarOf(t, map[string]string{"index.json": `{"manifests":[{},{}]}`}, ""),
	} {
		if err := Retag(io.Discard, in, "web:local-1"); !errors.Is(err, ErrUnsafeImage) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

package deploy

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
)

func writeSiteForPrecompress(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "site")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o750); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("compress me ", 500)
	for name, body := range map[string]string{
		"assets/app.js": big, "small.js": "x", "photo.png": big, "own.css": big, "own.css.gz": "shipped",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestPrecompressStaticTree(t *testing.T) {
	dir := writeSiteForPrecompress(t)
	before, err := HashStaticTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	precompressStaticTree(context.Background(), dir, slog.Default())

	for name, want := range map[string]bool{
		"assets/app.js.br": true, "assets/app.js.zst": true, "assets/app.js.gz": true, "own.css.zst": true,
		"small.js.br": false, "small.js.gz": false, "photo.png.gz": false, "assets/app.js.gz.partial": false,
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != want {
			t.Errorf("%s exists = %v, want %v", name, err == nil, want)
		}
	}
	if raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "own.css.gz"))); err != nil || string(raw) != "shipped" {
		t.Errorf("own.css.gz = %q, %v, want the file the build shipped", raw, err)
	}
	if got := generatedSidecars(dir); slices.Contains(got, "own.css.gz") {
		t.Errorf("list = %v, must not claim a shipped file", got)
	}
	after, err := HashStaticTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("stats after precompress = %+v, want %+v", after, before)
	}
}

func TestPrecompressBrotliSidecarDecodes(t *testing.T) {
	t.Setenv(EnvStaticPrecompressBrotliQuality, "4")
	dir := writeSiteForPrecompress(t)
	precompressStaticTree(context.Background(), dir, slog.Default())
	f, err := os.Open(filepath.Clean(filepath.Join(dir, "assets/app.js.br")))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // read-only handle
	got, err := io.ReadAll(brotli.NewReader(f))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "assets/app.js")))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("decoded %d bytes, want the %d of the original", len(got), len(want))
	}
}

func TestStaticBrotliQuality(t *testing.T) {
	for value, want := range map[string]int{"": 9, "0": 0, "11": 11, "12": 9, "-1": 9, "x": 9} {
		t.Setenv(EnvStaticPrecompressBrotliQuality, value)
		if got := staticBrotliQuality(); got != want {
			t.Errorf("quality(%q) = %d, want %d", value, got, want)
		}
	}
}

func TestPrecompressSettings(t *testing.T) {
	for _, tc := range []struct{ env, value string }{
		{EnvStaticPrecompress, "off"},
		{EnvStaticPrecompress, "false"},
		{EnvStaticPrecompressMinLength, "1000000"},
	} {
		t.Run(tc.env+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			dir := writeSiteForPrecompress(t)
			precompressStaticTree(context.Background(), dir, slog.Default())
			if _, err := os.Stat(filepath.Join(dir, "assets/app.js.gz")); err == nil {
				t.Error("sidecar written")
			}
		})
	}
}

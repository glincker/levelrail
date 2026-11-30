package supplychain

import (
	"log/slog"
	"testing"
)

func TestDefaultScannerImagesArePinnedByDigest(t *testing.T) {
	for _, img := range []string{DefaultTrivyImage, DefaultGrypeImage} {
		if !ImagePinnedByDigest(img) {
			t.Errorf("default image %q is not pinned by digest", img)
		}
	}
	for _, scanner := range []string{ScannerTrivy, ScannerGrype} {
		lookup := func(k string) (string, bool) { return scanner, k == EnvScanner }
		cfg := ConfigFromEnv(lookup, slog.Default())
		if !ImagePinnedByDigest(cfg.Image) {
			t.Errorf("%s config image %q is not pinned", scanner, cfg.Image)
		}
	}
}

func TestImagePinnedByDigest(t *testing.T) {
	good := "x/y:1@sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cases := map[string]bool{
		good:             true,
		"x/y:1":          false,
		"x/y@sha256:abc": false,
		"x/y@sha256:" + good[len(good)-64:len(good)-1] + "G": false,
		"": false,
	}
	for ref, want := range cases {
		if got := ImagePinnedByDigest(ref); got != want {
			t.Errorf("%q: got %v want %v", ref, got, want)
		}
	}
}

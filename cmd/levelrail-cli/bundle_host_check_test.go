package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/bundle"
)

func TestBundleHostChecks(t *testing.T) {
	m := &bundle.Manifest{Arch: []string{"amd64"}}
	var out bytes.Buffer
	if err := failedHostChecks(&out, bundleHostChecks(m, 100, 1000, 3, "amd64")); err != nil {
		t.Fatalf("expected pass: %v", err)
	}
	out.Reset()
	err := failedHostChecks(&out, bundleHostChecks(m, 100, 200, 3, "arm64"))
	if err == nil || !strings.Contains(err.Error(), "2 check(s) failed") {
		t.Fatalf("expected two failures, got %v", err)
	}
	if !strings.Contains(out.String(), "FAIL architecture") || !strings.Contains(out.String(), "FAIL disk space") {
		t.Fatalf("output missing failures: %s", out.String())
	}
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProxyImportNginx(t *testing.T) {
	src := "../../internal/nginxconf/testdata/shop/nginx.conf"
	out := filepath.Join(t.TempDir(), "iac")
	noEnv := func(string) (string, bool) { return "", false }
	run := func(args ...string) (int, string, string) {
		var o, e bytes.Buffer
		code := runProxy("lrail", append([]string{"import"}, args...), &o, &e, noEnv)
		return code, o.String(), e.String()
	}
	if code, o, e := run("nginx", src, "--out", out); code != exitOK || !strings.Contains(o, "unsupported") {
		t.Fatalf("code %d out %q err %q", code, o, e)
	}
	for _, f := range []string{"api.example.com.yaml", "import-report.md", "import-report.json"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Error(err)
		}
	}
	if code, _, e := run("nginx", src, "--out", out); code != exitValidation || !strings.Contains(e, "already exists") {
		t.Fatalf("overwrite: code %d err %q", code, e)
	}
	if code, o, _ := run("nginx", "--strict", src); code != exitValidation || !strings.Contains(o, "kind: Domain") {
		t.Fatalf("strict: code %d out %q", code, o)
	}
	if code, _, _ := run("apache", src); code != exitUsage {
		t.Fatalf("unknown source: code %d", code)
	}
}

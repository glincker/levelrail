package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportRecordThenGap(t *testing.T) {
	const token = "tok-cli-0123456789"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	dir := filepath.Join(t.TempDir(), "rec")
	env := func(k string) (string, bool) { return token, k == envImportSourceToken }
	var out, errOut bytes.Buffer
	code := runImport("x", []string{"record", "dokploy", "--url", srv.URL, "--out", dir, "--allow-loopback"}, &out, &errOut, env)
	if code != exitOK || strings.Contains(out.String()+errOut.String(), token) {
		t.Fatalf("code = %d, out = %s%s", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := runImport("x", []string{"gap", dir, "--json"}, &out, &errOut, env); code != exitOK || !strings.Contains(out.String(), `"not_recorded"`) {
		t.Fatalf("gap code = %d, out = %s%s", code, out.String(), errOut.String())
	}
}

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImportAdoptCommandTreeDiscover(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"managed_excluded":2,"candidates":[{"id":"container:web","name":"web","kind":"app",
			"containers":[{"name":"web","env":[{"name":"API_TOKEN","secret":true}]}],"would_create":[{"type":"app","name":"web"}]}]}`))
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runImport("lr", []string{"adopt", "discover", "web", "--api-url", srv.URL}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code != exitOK || !strings.Contains(out.String(), "env API_TOKEN (looks secret)") {
		t.Fatalf("code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
}

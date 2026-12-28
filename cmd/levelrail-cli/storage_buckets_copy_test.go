package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBucketCopyWritesNothingWithoutConfirmation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/b1/objects"):
			_, _ = io.WriteString(w, `{"objects":[{"key":"a","size":1}]}`)
		case strings.HasSuffix(r.URL.Path, "/objects"):
			_, _ = io.WriteString(w, `{"objects":[]}`)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	code := runBucketsCopy("levelrail", []string{"--from", "b1", "--to", "b2", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, env, strings.NewReader("n\n"))
	if code == exitOK {
		t.Fatalf("exit %d without confirmation: %s", code, errOut.String())
	}
}

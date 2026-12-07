package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProvidersAddReadsTokenFromStdinAndNeverEchoesIt(t *testing.T) {
	const tok = "tok-fake-stdin"
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"hostinger-ab12","provider":"hostinger","label":"main","status":"active"}`))
	}))
	defer srv.Close()
	old := providerStdin
	providerStdin = strings.NewReader(tok + "\n")
	defer func() { providerStdin = old }()

	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", []string{"providers", "add", "hostinger", "--name", "main", "--api-url", srv.URL}, &out, &errb, envMap())
	if code != exitOK {
		t.Fatalf("exit = %d stderr=%q", code, errb.String())
	}
	if got["token"] != tok || got["provider"] != "hostinger" || got["label"] != "main" {
		t.Fatalf("request body = %v", got)
	}
	if strings.Contains(out.String(), tok) || strings.Contains(errb.String(), tok) {
		t.Fatalf("token echoed: stdout=%q stderr=%q", out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "hostinger-ab12") {
		t.Fatalf("stdout = %q", out.String())
	}
}

func TestProvidersAddRejectsTokenFlag(t *testing.T) {
	old := providerStdin
	providerStdin = strings.NewReader("")
	defer func() { providerStdin = old }()
	var out, errb bytes.Buffer
	if code := run("levelrail-cli-test", []string{"providers", "add", "hostinger", "--token", "tok-fake"}, io.Discard, &errb, envMap()); code == exitOK {
		t.Fatalf("a --token flag was accepted: %q %q", out.String(), errb.String())
	}
}

package main

import (
	"bytes"
	"encoding/json"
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

func TestImportAdoptInPlaceDryRunThenApply(t *testing.T) {
	var applied bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Apply bool }
		_ = json.NewDecoder(r.Body).Decode(&body)
		applied = applied || body.Apply
		resp := `{"plan":{"records":[{"name":"a","containers":[{"name":"a-web-1"}]},{"name":"b","containers":[{"name":"b-web-1"}]},{"name":"c","containers":[{"name":"c-web-1"}]}],"skipped":[]}`
		if body.Apply {
			resp += `,"result":{"adopted":["a","b","c"],"restarts":0,"ports_identical":true,"volumes_identical":true}`
		}
		_, _ = w.Write([]byte(resp + "}"))
	}))
	defer srv.Close()
	run := func(extra ...string) string {
		var out, errOut bytes.Buffer
		code := runImport("lr", append([]string{"adopt", "in-place", "--api-url", srv.URL}, extra...), &out, &errOut, func(string) (string, bool) { return "", false })
		if code != exitOK {
			t.Fatalf("code=%d err=%s", code, errOut.String())
		}
		return out.String()
	}
	if got := run(); applied || !strings.Contains(got, "Nothing was changed") {
		t.Fatalf("dry run applied=%t out=%s", applied, got)
	}
	if got := run("--dry-run=false"); !applied || !strings.Contains(got, "Adopted 3, restarts 0, ports identical true, volumes identical true") {
		t.Fatalf("apply out=%s", got)
	}
}

func TestImportAdoptListGroupsBySuggestion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[
			{"name":"pg","kind":"database","suggestion":"watch","containers":[{"name":"pg"}]},
			{"name":"web","kind":"app","suggestion":"manage","containers":[{"name":"web"}]}]}`))
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runImport("lr", []string{"adopt", "discover", "--api-url", srv.URL}, &out, &errOut, func(string) (string, bool) { return "", false })
	got := out.String()
	manage, watch := strings.Index(got, "Manage:"), strings.Index(got, "Watch:")
	if code != exitOK || manage < 0 || watch < manage {
		t.Fatalf("code=%d out=%s err=%s", code, got, errOut.String())
	}
	for _, want := range []string{"next: lr containers claim web", "next: lr import adopt discover pg"} {
		if !strings.Contains(got, want) {
			t.Errorf("out %q lacks %q", got, want)
		}
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthLinkedJSONShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/linked-accounts" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"linked":[{"provider":"github","linked_at":"2026-12-03T00:00:00Z","provider_enabled":true,"can_unlink":false}],"available":[],"proof":"step_up"}`))
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	code := runAuth("lr", []string{"linked", "--json", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code != exitOK {
		t.Fatalf("exit = %d: %s", code, errOut.String())
	}
	var got struct {
		Linked []map[string]any `json:"linked"`
		Proof  string           `json:"proof"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", out.String(), err)
	}
	if len(got.Linked) != 1 || got.Linked[0]["can_unlink"] != false || got.Proof != "step_up" {
		t.Fatalf("got %s", out.String())
	}
}

func TestAuthLinkPrintDoesNotOpenABrowser(t *testing.T) {
	openBrowserFunc = func(context.Context, string) error {
		t.Error("opened a browser")
		return nil
	}
	t.Cleanup(func() { openBrowserFunc = openBrowser })

	var out, errOut bytes.Buffer
	code := runAuth("lr", []string{"link", "--print", "--api-url", "http://127.0.0.1:1", "github"}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code != exitOK {
		t.Fatalf("exit = %d: %s", code, errOut.String())
	}
	if got := out.String(); got != "http://127.0.0.1:1/settings/account?link=github\n" {
		t.Fatalf("out = %q", got)
	}
}

func TestAuthLinkRefusesAnUnknownProvider(t *testing.T) {
	var out, errOut bytes.Buffer
	code := runAuth("lr", []string{"link", "nope", "--print", "--api-url", "http://127.0.0.1:1"}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code == exitOK || out.Len() != 0 || !strings.Contains(errOut.String(), "unknown provider") {
		t.Fatalf("exit = %d, out = %q, err = %q", code, out.String(), errOut.String())
	}
}

func TestAuthLinkRefusesATurnedOffProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/linked-accounts" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"linked":[],"available":[{"provider":"google"}],"proof":"step_up"}`))
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	code := runAuth("lr", []string{"link", "github", "--print", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code == exitOK || out.Len() != 0 || !strings.Contains(errOut.String(), "use one of google") {
		t.Fatalf("exit = %d, out = %q, err = %q", code, out.String(), errOut.String())
	}
}

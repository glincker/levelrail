package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAppsInboxListenRefusesNonLocalTarget(t *testing.T) {
	for _, raw := range []string{"", "http://example.com/x", "http://10.0.0.5/x", "http://localhost.example.com/x",
		"http://user:pw@localhost/x", "ftp://localhost/x", "http://0.0.0.0/x"} {
		if _, err := parseForwardURL(raw); err == nil {
			t.Errorf("parseForwardURL(%q) accepted", raw)
		}
	}
	for _, raw := range []string{"http://localhost:3000/hook", "http://127.0.0.1/x", "https://[::1]:8443/x"} {
		if _, err := parseForwardURL(raw); err != nil {
			t.Errorf("parseForwardURL(%q): %v", raw, err)
		}
	}
}

func TestAppsInboxListenForwardsNewDeliveriesWithoutFollowingRedirects(t *testing.T) {
	var lists, followed atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/deliveries/new"):
			_, _ = io.WriteString(w, `{"id":"new","size":7,"headers":{"X-Event":["push"]},"body":"payload"}`)
		case strings.HasSuffix(r.URL.Path, "/deliveries"):
			if lists.Add(1) == 1 {
				_, _ = io.WriteString(w, `[{"id":"old"}]`)
				return
			}
			_, _ = io.WriteString(w, `[{"id":"new"},{"id":"old"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got atomic.Value
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/hook" {
			followed.Add(1)
			return
		}
		body, _ := io.ReadAll(r.Body)
		got.Store(r.Header.Get("X-Event") + " " + string(body))
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer local.Close()

	target, err := parseForwardURL(local.URL + "/hook")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	l := &inboxListener{client: NewClient(api.URL, "tok"), app: "shop", hookID: "h1", target: target,
		hc: localForwardClient(), stdout: &out, stderr: io.Discard}
	done := make(chan error, 1)
	go func() { done <- l.run(ctx, 5*time.Millisecond) }()
	for lists.Load() < 4 && ctx.Err() == nil {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if got.Load() != "push payload" {
		t.Errorf("forwarded = %v, want the new delivery", got.Load())
	}
	if followed.Load() != 0 {
		t.Error("the redirect was followed")
	}
	if out.String() != "new  7 bytes  HTTP 307\n" {
		t.Errorf("output = %q", out.String())
	}
}

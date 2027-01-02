package webhookrelay

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func testRelay(edit func(*Limits)) (*Relay, *time.Time) {
	l := DefaultLimits()
	if edit != nil {
		edit(&l)
	}
	r := New(l)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }
	return r, &now
}

func open(t *testing.T, r *Relay) (Hook, string) {
	t.Helper()
	h, token, err := r.Open("u1", 0)
	if err != nil {
		t.Fatal(err)
	}
	return h, token
}

func post(body string) *http.Request {
	return httptest.NewRequest(http.MethodPost, "/in", strings.NewReader(body))
}

func list(t *testing.T, r *Relay, id string) []Entry {
	t.Helper()
	out, err := r.Next(context.Background(), "u1", id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRelayDeliversUnchangedWithoutCredentials(t *testing.T) {
	r, _ := testRelay(nil)
	h, token := open(t, r)
	req := httptest.NewRequest(http.MethodPost, "/in?b=2&token=s3&a=%20", strings.NewReader(`{"ok":1}`))
	req.Header.Set("X-Hub-Signature-256", "sha256=abc")
	req.Header.Set("Content-Type", "application/json")
	for _, name := range []string{"Authorization", "Cookie", "X-Gitlab-Token", "X-Api-Key"} {
		req.Header.Set(name, "s3")
	}
	req.Header.Set("X-Forwarded-For", "10.0.0.1")
	if _, err := r.Accept(token, "/git%2Fpush", req); err != nil {
		t.Fatal(err)
	}
	stored := list(t, r, h.ID)[0]
	if want := []string{"Authorization", "Cookie", "X-Api-Key", "X-Gitlab-Token", "?token"}; !slices.Equal(stored.Withheld, want) {
		t.Fatalf("withheld = %v", stored.Withheld)
	}

	var got *http.Request
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		got = req.Clone(context.Background())
		body, _ = io.ReadAll(req.Body)
		w.Header().Set("Location", "http://example.invalid/")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()
	target, err := ParseTarget(srv.URL + "/base/")
	if err != nil {
		t.Fatal(err)
	}
	status, err := Forward(context.Background(), srv.Client(), target, stored)
	if err != nil || status != http.StatusFound {
		t.Fatalf("status %d, err %v", status, err)
	}
	if got.URL.EscapedPath() != "/base/git%2Fpush" || got.URL.RawQuery != "b=2&a=%20" || string(body) != `{"ok":1}` {
		t.Fatalf("path %q query %q body %q", got.URL.EscapedPath(), got.URL.RawQuery, body)
	}
	if got.Header.Get("X-Hub-Signature-256") != "sha256=abc" || got.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("headers lost: %v", got.Header)
	}
	for _, name := range []string{"Authorization", "Cookie", "X-Gitlab-Token", "X-Api-Key", "X-Forwarded-For"} {
		if got.Header.Get(name) != "" {
			t.Errorf("%s was relayed", name)
		}
	}
}

func TestRelayRefusesOversizeAndUnknown(t *testing.T) {
	r, _ := testRelay(func(l *Limits) { l.MaxBodyBytes, l.MaxHeaderBytes = 4, 64 })
	h, token := open(t, r)
	chunked := post("12345")
	chunked.ContentLength = -1
	wide := post("ok")
	wide.Header.Set("X-Big", strings.Repeat("a", 100))
	for _, req := range []*http.Request{post("12345"), chunked, wide} {
		if _, err := r.Accept(token, "", req); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err = %v", err)
		}
	}
	if _, err := r.Accept(token, "", post("1234")); err != nil {
		t.Fatalf("body at the limit: %v", err)
	}
	if _, err := r.Accept(h.ID, "", post("x")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the hook id must not work as the token: %v", err)
	}
	if _, err := r.Next(context.Background(), "u2", h.ID, 0, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another owner read the hook: %v", err)
	}
	if err := r.Close("u2", h.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another owner closed the hook: %v", err)
	}
}

func TestRelayCaps(t *testing.T) {
	r, _ := testRelay(func(l *Limits) { l.MaxEntries, l.MaxTotalBytes, l.MaxOwnerHooks = 2, 30, 2 })
	a, tokenA := open(t, r)
	_, tokenB := open(t, r)
	if _, _, err := r.Open("u1", 0); !errors.Is(err, ErrTooManyHooks) {
		t.Fatalf("err = %v", err)
	}
	for _, body := range []string{"aaaaa", "bbbbb", "ccccc"} { // 9 bytes each with the method
		if _, err := r.Accept(tokenA, "", post(body)); err != nil {
			t.Fatal(err)
		}
	}
	got := list(t, r, a.ID)
	if len(got) != 2 || got[0].Seq != 2 || string(got[1].Body) != "ccccc" {
		t.Fatalf("entries = %+v", got)
	}
	if _, err := r.Accept(tokenB, "", post("0123456789")); !errors.Is(err, ErrFull) {
		t.Fatalf("err = %v", err)
	}
	if err := r.Close("u1", a.ID); err != nil || r.total != 0 {
		t.Fatalf("close: %v, total %d", err, r.total)
	}
}

func TestRelayExpiry(t *testing.T) {
	r, now := testRelay(func(l *Limits) { l.Retention, l.HookTTL = time.Minute, time.Hour })
	h, token, err := r.Open("u1", 48*time.Hour)
	if err != nil || h.ExpiresAt.Sub(h.CreatedAt) != time.Hour {
		t.Fatalf("ttl not capped: %v %v", h, err)
	}
	if _, err := r.Accept(token, "", post("x")); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	if got := list(t, r, h.ID); len(got) != 0 || r.total != 0 {
		t.Fatalf("old request kept: %v, total %d", got, r.total)
	}
	*now = now.Add(time.Hour)
	if _, err := r.Accept(token, "", post("x")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired URL accepted: %v", err)
	}
}

func TestRelayLongPollWakes(t *testing.T) {
	r, _ := testRelay(nil)
	h, token := open(t, r)
	done := make(chan []Entry)
	go func() {
		out, _ := r.Next(context.Background(), "u1", h.ID, 0, time.Minute)
		done <- out
	}()
	if _, err := r.Accept(token, "", post("x")); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-done:
		if len(out) != 1 {
			t.Fatalf("entries = %v", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("long poll did not wake")
	}
}

func TestParseTargetAndLimitsFromEnv(t *testing.T) {
	for in, want := range map[string]string{"3000": "http://localhost:3000", "localhost:3000": "http://localhost:3000", "https://h/p": "https://h/p"} {
		if u, err := ParseTarget(in); err != nil || u.String() != want {
			t.Errorf("ParseTarget(%q) = %v, %v", in, u, err)
		}
	}
	for _, in := range []string{"", "ftp://h", "http://u:p@h"} {
		if _, err := ParseTarget(in); !errors.Is(err, ErrTarget) {
			t.Errorf("ParseTarget(%q) err = %v", in, err)
		}
	}
	env := map[string]string{EnvMaxBodyBytes: "10", EnvRetention: "2m", EnvMaxEntries: "-1"}
	l := LimitsFromEnv(func(k string) string { return env[k] })
	if l.MaxBodyBytes != 10 || l.Retention != 2*time.Minute || l.MaxEntries != DefaultLimits().MaxEntries {
		t.Fatalf("limits = %+v", l)
	}
}

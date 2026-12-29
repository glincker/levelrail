package alerting

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSplitGenericAuth(t *testing.T) {
	for _, tc := range []struct{ in, url, header string }{
		{"https://h.example/x?a=1", "https://h.example/x?a=1", ""},
		{"https://h.example/x#auth=tok", "https://h.example/x", "Bearer tok"},
		{"https://h.example/x#auth=a%2Bb%23c", "https://h.example/x", "Bearer a+b#c"},
		{"https://h.example/x#section", "https://h.example/x", ""},
		{"https://h.example/x#auth=", "https://h.example/x", ""},
	} {
		u, h := splitGenericAuth(tc.in)
		if u != tc.url || h != tc.header {
			t.Errorf("splitGenericAuth(%q) = %q, %q, want %q, %q", tc.in, u, h, tc.url, tc.header)
		}
	}
}

func TestPostGeneric_SendsHeaderAndNeverTheFragment(t *testing.T) {
	var auth, uri string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		auth, uri = r.Header.Get("Authorization"), r.RequestURI
	}))
	defer srv.Close()
	if err := postGeneric(context.Background(), srv.Client(), srv.URL+"/hook#auth=s3cret", map[string]string{}); err != nil {
		t.Fatalf("postGeneric() error = %v", err)
	}
	if auth != "Bearer s3cret" || uri != "/hook" {
		t.Fatalf("auth = %q uri = %q", auth, uri)
	}
}

func TestPostGeneric_ErrorAndMaskHideToken(t *testing.T) {
	const target = "http://127.0.0.1:1/hook#auth=s3cret"
	err := postGeneric(context.Background(), http.DefaultClient, target, map[string]string{})
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("error = %v, want a failure that does not name the token", err)
	}
	if masked := MaskNotifyTarget(NotifyGeneric, target); strings.Contains(masked, "s3cret") {
		t.Fatalf("masked = %q", masked)
	}
}

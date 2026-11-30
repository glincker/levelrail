package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serverVersionCalls(t *testing.T, token, headerName, value string) []string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header()[headerName] = []string{value}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	var got []string
	c := NewClient(srv.URL, token, WithServerVersion(func(u, v string) {
		if u != srv.URL {
			t.Errorf("server url %q", u)
		}
		got = append(got, v)
	}))
	if _, err := c.ListApps(context.Background()); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestServerVersionHeader(t *testing.T) {
	if got := serverVersionCalls(t, "tok", ServerVersionHeader, "v1.5.16"); len(got) != 1 || got[0] != "v1.5.16" {
		t.Errorf("want one call with v1.5.16, got %v", got)
	}
	if got := serverVersionCalls(t, "tok", "x-levelrail-version", "1.6.0"); len(got) != 1 {
		t.Errorf("lowercase header name: %v", got)
	}
	if got := serverVersionCalls(t, "tok", "X-Other", "1.6.0"); len(got) != 0 {
		t.Errorf("absent header must not call back: %v", got)
	}
	if got := serverVersionCalls(t, "", ServerVersionHeader, "1.6.0"); len(got) != 0 {
		t.Errorf("no token must not call back: %v", got)
	}
}

func TestServerVersionHeaderRejectsGarbage(t *testing.T) {
	for name, v := range map[string]string{
		"empty": "",
		"long":  strings.Repeat("9", 300),
		"inner": "1.5 .0",
	} {
		if got := serverVersionCalls(t, "tok", ServerVersionHeader, v); len(got) != 0 {
			t.Errorf("%s: accepted %v", name, got)
		}
	}
	// A Go server cannot emit raw control bytes, so check the validator directly.
	for _, v := range []string{"1.5\x01.0", "1.5.0\x1b[31m", "1.5.0\r\nX: y", "1.5.0\u00e9", "\x00", "1.5\n.0"} {
		if got := cleanServerVersion(v); got != "" {
			t.Errorf("accepted %q as %q", v, got)
		}
	}
	if got := cleanServerVersion(" v1.5.16 "); got != "v1.5.16" {
		t.Errorf("trim: %q", got)
	}
}

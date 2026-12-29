package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestTokenExpiryNoticeOncePerRun(t *testing.T) {
	tokenExpiryNoticed.Store(false)
	t.Cleanup(func() { tokenExpiryNoticed.Store(false) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(apiclient.TokenExpiresHeader, "2030-01-02T12:00:00Z")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	var errOut bytes.Buffer
	c := NewClient(srv.URL, "secret-token", tokenExpiryNotice("levelrail-cli", "notice-test", &errOut))
	for range 2 {
		if _, err := c.ListApps(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	got := errOut.String()
	if strings.Count(got, "warning:") != 1 || !strings.Contains(got, "2030-01-02") || !strings.Contains(got, "tokens rotate") {
		t.Errorf("notice = %q", got)
	}
	if strings.Contains(got, "secret-token") {
		t.Error("notice carries the token")
	}
}

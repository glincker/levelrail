package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvitesResendKeepsOldInvite(t *testing.T) {
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes = append(writes, r.Method+" "+r.URL.Path)
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runInvites("levelrail-cli", []string{"resend", "inv_1", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, func(string) (string, bool) { return "", false })
	got := out.String() + errOut.String()
	if code == exitOK || !strings.Contains(got, "old invite is kept") {
		t.Errorf("code %d out %q", code, got)
	}
	if len(writes) != 0 {
		t.Errorf("old invite touched: %v", writes)
	}
}

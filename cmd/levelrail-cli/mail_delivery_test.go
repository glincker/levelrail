package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMailQueueRetryRefusesEmptyIDs(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	noEnv := func(string) (string, bool) { return "", false }
	for _, ids := range []string{"", " , "} {
		var out, errOut bytes.Buffer
		code := runMailQueueRetry("cli", []string{"--api-url", srv.URL, "--token", "t", "--cause", "spf", "--ids", ids}, &out, &errOut, noEnv)
		if code == 0 || calls != 0 || !strings.Contains(out.String()+errOut.String(), "names no queue id") {
			t.Errorf("--ids %q = %d, %d calls, %s%s, want a refusal and no call", ids, code, calls, out.String(), errOut.String())
		}
	}
}

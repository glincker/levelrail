package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeployApprovalsWaitExitCodes(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   int
	}{{"approved", exitOK}, {"rejected", exitDeployFailed}, {"expired", exitDeployFailed}, {"pending", exitDeployTimeout}} {
		t.Run(tc.status, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"id":"a1","status":"` + tc.status + `"}`))
			}))
			defer srv.Close()
			var out, errOut bytes.Buffer
			code := run("levelrail-cli-test", []string{"deploy-approvals", "wait", "a1", "--timeout", "20ms", "--interval", "1ms", "--api-url", srv.URL}, &out, &errOut, envMap())
			if code != tc.want {
				t.Fatalf("exit %d, want %d: %s", code, tc.want, errOut.String())
			}
		})
	}
}

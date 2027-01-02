package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNodesProfileCopyExitCodeOnTargetError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"fingerprint":"f","targets":[{"node_id":"n2","name":"two","changes":[],"error":"boom"}]}`))
	}))
	defer srv.Close()
	for _, extra := range [][]string{nil, {"--json"}} {
		var out, errOut bytes.Buffer
		args := append([]string{"n1", "--to", "n2", "--apply", "--api-url", srv.URL}, extra...)
		code := runNodesProfileCopy("lr", args, &out, &errOut, func(string) (string, bool) { return "", false })
		if code != exitCheckFailed {
			t.Errorf("%v: code %d, out=%s err=%s", extra, code, out.String(), errOut.String())
		}
	}
}

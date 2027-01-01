package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestImportAdoptMoveExitCodeOnCopyFailure(t *testing.T) {
	for status, want := range map[string]int{"failed": exitCheckFailed, "missing": exitOK} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				_, _ = w.Write([]byte(`{"app":"web","volumes":[{"source":"a","dest":"b","status":"` + status + `"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"root":"/srv","projects":[{"name":"web","path":"/srv/web"}]}`))
		}))
		for _, extra := range [][]string{nil, {"--json"}} {
			var out, errOut bytes.Buffer
			args := append([]string{"adopt", "move", "/srv", "web", "--yes", "--api-url", srv.URL}, extra...)
			code := runImport("lr", args, &out, &errOut, func(string) (string, bool) { return "", false })
			if code != want {
				t.Errorf("%s %v: code %d, want %d, err=%s", status, extra, code, want, errOut.String())
			}
		}
		srv.Close()
	}
}

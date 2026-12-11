package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppsSharesAttachKeepsExistingAndCheckFails(t *testing.T) {
	var sent apiclient.SetAppSharesRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &sent)
		}
		_, _ = w.Write([]byte(`{"name":"web","mounts":[{"name":"old","share":"nas","share_id":"ns_1","container_path":"/old","status":"error","error":"NAS nas:2049 is not reachable"}]}`))
	}))
	defer srv.Close()
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := runAppsShares("levelrail-cli", append(args, "--api-url", srv.URL, "--token", "t"), &out, &errOut, func(string) (string, bool) { return "", false })
		return code, out.String() + errOut.String()
	}

	if code, out := run("attach", "web", "--name", "new", "--share", "nas", "--path", "/new"); code != exitOK {
		t.Fatalf("attach: code = %d, %s", code, out)
	}
	if len(sent.Mounts) != 2 || sent.Mounts[0].Share != "ns_1" || sent.Mounts[1].Name != "new" || sent.Force {
		t.Fatalf("sent = %+v", sent)
	}
	if code, out := run("check", "web", "--json"); code != exitCheckFailed || !strings.Contains(out, "not reachable") {
		t.Fatalf("check: code = %d, %s", code, out)
	}
	if code, _ := run("detach", "web", "--name", "missing"); code != exitValidation {
		t.Fatalf("detach missing: code = %d", code)
	}
}

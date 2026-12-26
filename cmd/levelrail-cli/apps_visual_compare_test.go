package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppsVisualCompare_Output(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/deploys/visual-compare" {
			http.NotFound(w, r)
			return
		}
		query = r.URL.RawQuery
		writeJSONResp(w, http.StatusOK, apiclient.VisualCompare{
			State: "ok", Changed: true, ChangedPercent: 12.5,
			From:  apiclient.VisualSide{DeployID: "a"},
			To:    apiclient.VisualSide{DeployID: "b"},
			Areas: []apiclient.VisualArea{{Width: 1, Height: 1}},
		})
	}))
	t.Cleanup(srv.Close)

	var out, errb bytes.Buffer
	args := []string{"apps", "visual-compare", "web", "--from", "a", "--api-url", srv.URL, "--token", "t"}
	if code := run("levelrail-cli", args, &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if query != "from=a" || !strings.Contains(out.String(), "from a to b: changed 12.5% in 1 area(s)") {
		t.Fatalf("query %q, output %q", query, out.String())
	}

	out.Reset()
	if code := run("levelrail-cli", append(args, "--to", "b", "--json"), &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var got apiclient.VisualCompare
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || !got.Changed || query != "from=a&to=b" {
		t.Fatalf("err %v, query %q, output %s", err, query, out.String())
	}
}

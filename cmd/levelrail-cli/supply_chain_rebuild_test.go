package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_SupplyChainSearchRebuild(t *testing.T) {
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/supply-chain/search":
			_ = json.NewEncoder(w).Encode(apiclient.SupplyChainSearchResult{Matches: []apiclient.SupplyChainSearchMatch{
				{App: "web", FixedVersions: []string{"2"}}, {App: "web", FixedVersions: []string{"3"}},
				{App: "api", FixedVersions: []string{"2"}}, {App: "nofix"},
			}})
		case r.Method == http.MethodPost:
			posts = append(posts, r.URL.Path)
			_ = json.NewEncoder(w).Encode(apiclient.BaseImageRebuildQueued{App: "web", DeployID: "d1"})
		default:
			_ = json.NewEncoder(w).Encode(apiclient.BaseImageStatus{Rebuild: apiclient.BaseImageRebuild{
				Available: strings.Contains(r.URL.Path, "/web/"), Reason: "no_update",
			}})
		}
	}))
	t.Cleanup(srv.Close)
	for _, tc := range []struct {
		args  []string
		want  string
		posts []string
	}{
		{[]string{"--rebuild"}, "nothing was rebuilt", nil},
		{[]string{"--rebuild", "--yes"}, "web: queued d1", []string{"/api/v1/apps/web/base-image/rebuild"}},
	} {
		posts = nil
		var stdout, stderr bytes.Buffer
		args := append([]string{"supply-chain", "search", "openssl"}, tc.args...)
		code := run("lr", append(args, "--token", "t", "--api-url", srv.URL), &stdout, &stderr, envMap())
		if code != exitOK || !slices.Equal(posts, tc.posts) {
			t.Fatalf("%v: exit %d, posts %v, stderr %q", tc.args, code, posts, stderr.String())
		}
		if got := stdout.String(); !strings.Contains(got, tc.want) || !strings.Contains(got, "api: skipped") || strings.Contains(got, "nofix") {
			t.Errorf("%v: stdout = %q", tc.args, got)
		}
	}
}

func TestRun_SupplyChainSearchRebuildFailureKeepsOneJSONDocument(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/supply-chain/search" {
			_ = json.NewEncoder(w).Encode(apiclient.SupplyChainSearchResult{Matches: []apiclient.SupplyChainSearchMatch{
				{App: "web", FixedVersions: []string{"2"}},
			}})
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	var stdout, stderr bytes.Buffer
	code := run("lr", []string{"supply-chain", "search", "openssl", "--rebuild", "--json", "--token", "t", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if code == exitOK {
		t.Fatal("a failed app must fail the command")
	}
	if !json.Valid(stdout.Bytes()) {
		t.Errorf("stdout = %q, want one JSON document", stdout.String())
	}
}

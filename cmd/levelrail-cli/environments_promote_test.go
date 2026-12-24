package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEnvironmentsPromoteDryRunSendsNoPost(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"project_id":"p","apps":[{"source_app":"web-staging","target_app":"web-production","from_image":"a:2","to_image":"a:1","status":"changed"}],"changed":1}`))
	}))
	defer srv.Close()
	base := []string{"environments", "promote", "p", "--from", "e1", "--to", "e2", "--token", "t", "--api-url", srv.URL}
	code, out, _ := runIaC(append(base, "--dry-run"), nil)
	if code != exitOK || !strings.Contains(out, "web-production") {
		t.Fatalf("dry-run code = %d, out = %q", code, out)
	}
	if posts.Load() != 0 {
		t.Fatalf("dry-run sent %d POST requests, want 0", posts.Load())
	}
	if code, _, _ := runIaC(append(base, "--dry-run", "--wait"), nil); code == exitOK || posts.Load() != 0 {
		t.Fatalf("--dry-run with --wait must be a usage error, code = %d", code)
	}
}

func TestEnvironmentsPromoteWaitExitsNonZeroForHeldApps(t *testing.T) {
	const same = `{"source_app":"db-staging","target_app":"db-production","status":"unchanged"}`
	for name, tc := range map[string]struct {
		row  string
		want int
	}{
		"blocked":   {`{"source_app":"web-staging","target_app":"web-production","status":"blocked","reason":"deploy freeze: launch"}`, exitDeployNotHealthy},
		"approval":  {`{"source_app":"web-staging","target_app":"web-production","status":"pending_approval"}`, exitDeployNotHealthy},
		"failed":    {`{"source_app":"web-staging","target_app":"web-production","status":"failed","reason":"boom"}`, exitDeployFailed},
		"unchanged": {same, exitOK},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"project_id":"p","apps":[` + tc.row + `,` + same + `]}`))
				return
			}
			_, _ = w.Write([]byte(`{"project_id":"p","apps":[]}`))
		}))
		args := []string{"environments", "promote", "p", "--from", "e1", "--to", "e2", "--token", "t", "--api-url", srv.URL}
		if code, _, _ := runIaC(args, nil); code != exitOK {
			t.Errorf("%s without --wait: code = %d, want 0", name, code)
		}
		code, _, errOut := runIaC(append(args, "--wait"), nil)
		if code != tc.want || (tc.want != exitOK) != strings.Contains(errOut, "not promoted: web-production") {
			t.Errorf("%s: code = %d, want %d, stderr = %q", name, code, tc.want, errOut)
		}
		srv.Close()
	}
}

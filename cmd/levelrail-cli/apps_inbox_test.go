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

func TestRun_AppsInboxCreate(t *testing.T) {
	var got apiclient.WebhookInboxHookInput
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(apiclient.WebhookInboxHook{ID: "h1", Name: got.Name, URLPath: "/api/v1/hooks/inbox/h1/tok"})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "inbox", "create", "web", "gh", "--api-url", srv.URL})

	if got.Name != "gh" || got.Mode != "github" || len(got.Secret) < 16 {
		t.Errorf("request = name %q mode %q secret length %d", got.Name, got.Mode, len(got.Secret))
	}
	if !strings.Contains(stdout, srv.URL+"/api/v1/hooks/inbox/h1/tok") || !strings.Contains(stdout, got.Secret) {
		t.Errorf("stdout is missing the address or the generated secret")
	}
}

func TestRun_AppsInboxNeedsConfirm(t *testing.T) {
	for _, args := range [][]string{{"delete", "web", "h1"}, {"test", "web", "h1"}, {"replay", "web", "h1", "d1"}} {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { calls++ }))
		var stdout, stderr bytes.Buffer
		code := run("levelrail-cli-test", append(append([]string{"apps", "inbox"}, args...), "--api-url", srv.URL), &stdout, &stderr, envMap())
		srv.Close()
		if code == exitOK || calls != 0 {
			t.Errorf("%s without --yes: exit %d, %d requests", args[0], code, calls)
		}
	}
}

func TestRun_AppsInboxDeliveriesShowsRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/deliveries") {
			_, _ = w.Write([]byte("[]"))
			return
		}
		_ = json.NewEncoder(w).Encode([]apiclient.WebhookInboxHook{{ID: "h1", LastRefusal: &apiclient.WebhookInboxRefusal{Reason: "bad_signature", Count: 14}}})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "inbox", "deliveries", "web", "h1", "--api-url", srv.URL})

	if !strings.Contains(stdout, "last refused: bad signature, 14 times") {
		t.Errorf("stdout = %q", stdout)
	}
}

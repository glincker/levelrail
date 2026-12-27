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

func TestUploadLimitHintOffersTheNewCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/ingress-limits/upload-hint" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(apiclient.UploadLimitHint{Count: 2, WindowSeconds: 86400, LimitBytes: 1 << 20, SuggestedBytes: 4 << 20})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	args := []string{"ingress-limits", "upload-hint", "web", "--api-url", srv.URL}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d: %s", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "ingress-limits set web --max-body 4194304") {
		t.Errorf("stdout = %q", stdout.String())
	}
}

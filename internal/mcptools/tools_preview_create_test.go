package mcptools

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCreatePreviewTool(t *testing.T) {
	var sent apiclient.ImagePreviewRequest
	var path string
	session := newOptionsSession(t, Options{Mode: ModeFull, AllowWrite: true}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			path = r.URL.Path
			_ = json.NewDecoder(r.Body).Decode(&sent)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"pr_number":7,"status":"running","domain":"pr-7.example.test"}`)
	}))
	var out createPreviewOutput
	decodeStructured(t, call(t, session, "create_preview", map[string]any{"name": "web", "pr_number": 7, "image": "web:pr7", "confirm": "web"}), &out)
	if path != "/api/v1/apps/web/previews" || sent.PRNumber != 7 || sent.Image != "web:pr7" || out.Status != "running" {
		t.Fatalf("path %q, sent %+v, out %+v", path, sent, out)
	}
	path = ""
	res := call(t, session, "create_preview", map[string]any{"name": "web", "pr_number": 7, "image": "web:pr7", "confirm": "nope"})
	if !res.IsError || path != "" {
		t.Fatalf("wrong confirm must not call the API, path %q", path)
	}
}

func TestCreatePreviewTool_Surface403(t *testing.T) {
	session := newOptionsSession(t, Options{Mode: ModeFull, AllowWrite: true}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"token lacks the required ability"}`)
	}))
	if res := call(t, session, "create_preview", map[string]any{"name": "web", "pr_number": 7, "confirm": "web"}); !res.IsError {
		t.Fatal("want a tool error for a 403")
	}
}

package mcptools

import (
	"io"
	"net/http"
	"slices"
	"testing"
)

func TestRetryTools(t *testing.T) {
	var posted []string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		posted = append(posted, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"resumed":2,"message":"queued"}`)
	})
	var resumed resumeAppOutput
	decodeStructured(t, call(t, session, "resume_app", map[string]any{"name": "web"}), &resumed)
	var built retryBuildOutput
	decodeStructured(t, call(t, session, "retry_build", map[string]any{"name": "web", "build_id": "dep_1"}), &built)
	var retried retryProvisionOutput
	decodeStructured(t, call(t, session, "retry_database_provision", map[string]any{"name": "main"}), &retried)

	want := []string{
		"POST /api/v1/apps/web/resume",
		"POST /api/v1/apps/web/builds/dep_1/retry",
		"POST /api/v1/databases/main/provision/retry",
	}
	if !slices.Equal(posted, want) {
		t.Fatalf("calls = %v, want %v", posted, want)
	}
	if resumed.Resumed != 2 || built.Message != "queued" || !retried.Started {
		t.Fatalf("results = %+v %+v %+v", resumed, built, retried)
	}
}

func TestRetryTools_Surface403(t *testing.T) {
	assertToolsSurface403(t, []toolCase{
		{tool: "resume_app", args: map[string]any{"name": "web"}},
		{tool: "retry_build", args: map[string]any{"name": "web", "build_id": "dep_1"}},
		{tool: "retry_database_provision", args: map[string]any{"name": "main"}},
	})
}

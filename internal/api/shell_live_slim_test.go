package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestShellLiveSlimsDoctorAndFailingApps(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.RequestURI() {
		case "/api/v1/system/doctor":
			_, _ = w.Write([]byte(`{"ok":false,"checks":[{"code":"a","name":"A","status":"ok","message":"fine","evidence":"x"},{"code":"b","name":"B","status":"fail","message":"bad","fix":"run it","class":"incident","evidence":"y"}],"silenced":1}`))
		case "/api/v1/apps?status=failing&limit=100":
			_, _ = w.Write([]byte(`[{"name":"web","image":"i","env":{"K":"v"},"status":{"variant":"destructive","label":"Failed"}}]`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	})
	s := &shellLive{inner: inner, paths: func(*http.Request) []string {
		return []string{"/api/v1/system/doctor", "/api/v1/apps?status=failing&limit=100"}
	}}
	rec := httptest.NewRecorder()
	s.handle(rec, httptest.NewRequest(http.MethodGet, "/api/v1/shell/live", nil))
	var got shellLiveResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	doc := string(got.Entries["/api/v1/system/doctor"].Body)
	if strings.Contains(doc, `"fine"`) || strings.Contains(doc, "evidence") || strings.Contains(doc, "run it") {
		t.Fatalf("doctor not slimmed: %s", doc)
	}
	if !strings.Contains(doc, `"bad"`) || !strings.Contains(doc, `"silenced":1`) || !strings.Contains(doc, `"incident"`) {
		t.Fatalf("doctor lost fields the shell reads: %s", doc)
	}
	apps := string(got.Entries["/api/v1/apps?status=failing&limit=100"].Body)
	if apps != `[{"name":"web","status":{"variant":"destructive","label":"Failed"}}]` {
		t.Fatalf("apps body: %s", apps)
	}
}

func TestShellLiveSlimsOlderChangelogNotes(t *testing.T) {
	got, ok := slimChangelogBody(json.RawMessage(`{"current_version":"2","entries":[{"version":"2","date":"d","bullets":["new"]},{"version":"1","date":"c","bullets":["old"]}]}`))
	want := `{"current_version":"2","entries":[{"version":"2","date":"d","bullets":["new"]},{"version":"1","date":"c","bullets":[]}]}`
	if !ok || string(got) != want {
		t.Fatalf("changelog body: %s", got)
	}
}

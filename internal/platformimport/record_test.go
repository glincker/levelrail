package platformimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const recordToken = "tok-PLANTED-0123456789"

var recordPlanted = []string{recordToken, "PLANTED", "alice", "Alice", "10.9.8.7", "corp.example", "987654321", "hunter2"}

func recordServer(t *testing.T) *httptest.Server {
	t.Helper()
	replies := map[string]string{
		"/api/v1/projects":                           `[{"uuid":"PLANTED-uuid","name":"Alice Smith","alice@corp.example":"x","alice":{"hunter2":1},"owner_phone":987654321,"build_pack":"hunter2"}]`,
		"/api/v1/projects/PLANTED-uuid/environments": `[{"name":"corp.example","uuid":"u"}]`,
		"/api/v1/projects/PLANTED-uuid/corp.example": `{"applications":[{"uuid":"a1","name":"alice-app","build_pack":"nixpacks","fqdn":"https://shop.corp.example","health_check_interval":987654321,
			"environment_variables":{"HUNTER2_PLANTED":"hunter2","alice":"x"},"settings":{"PLANTED":"10.9.8.7","is_alice":true},"new_status":"` + recordToken + `","tags":[{"alice":"hunter2"}]}]}`,
		"/api/v1/servers":                  `[{"name":"alice-box","ip":"10.9.8.7","proxy":{"type":"traefik"}}]`,
		"/api/v1/databases":                `[]`,
		"/api/v1/applications/a1/envs":     `[{"key":"HUNTER2_PLANTED","value":"hunter2","real_value":"` + recordToken + `"}]`,
		"/api/v1/applications/a1/storages": `{"file_storages":[{"mount_path":"/a","content":"password=hunter2"}]}`,
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := replies[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("no hunter2 " + recordToken))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func recordOpts() RecordOptions {
	return RecordOptions{Client: ClientOptions{Policy: NetworkPolicy{AllowLoopback: true}}}
}

func TestRecordRedactsPlantedSecrets(t *testing.T) {
	srv := recordServer(t)
	dir := filepath.Join(t.TempDir(), "rec")
	man, err := Record(context.Background(), Coolify, srv.URL, recordToken, dir, recordOpts())
	if err != nil {
		t.Fatal(err)
	}
	if man.WithheldKeys == 0 || len(man.Files) < 5 {
		t.Fatalf("manifest = %+v", man)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %v, %v", e.Name(), info.Mode(), err)
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // test temp dir
		if err != nil {
			t.Fatal(err)
		}
		all.Write(data)
	}
	out := all.String()
	for _, p := range append(recordPlanted, srv.URL, "HUNTER2") {
		if strings.Contains(out, p) {
			t.Errorf("planted %q reached the output", p)
		}
	}
	for _, want := range []string{`"build_pack": "nixpacks"`, `"new_status": "redacted"`, `"traefik"`, "/api/v1/applications/{}/envs"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if _, err := Record(context.Background(), Coolify, srv.URL, recordToken, dir, recordOpts()); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("second run err = %v", err)
	}
}

func TestRecordBoundsAndGuard(t *testing.T) {
	srv := recordServer(t)
	t.Setenv(RecordMaxBytesEnv, "60")
	man, err := Record(context.Background(), Coolify, srv.URL, recordToken, t.TempDir(), recordOpts())
	if err != nil || !man.Incomplete || man.Skipped == 0 {
		t.Fatalf("man = %+v, err = %v", man, err)
	}
	_, err = Record(context.Background(), Coolify, srv.URL, recordToken, t.TempDir(), RecordOptions{})
	if err == nil || strings.Contains(err.Error(), recordToken) {
		t.Fatalf("loopback without opt-in: err = %v", err)
	}
}

func TestRecordMapKeysAreWithheld(t *testing.T) {
	r := newRedactor(recordRoutes(Heroku), nil)
	rt, ok := matchRoute(recordRoutes(Heroku), "/apps/x/config-vars")
	if !ok {
		t.Fatal("no route")
	}
	got, _ := r.value(map[string]any{"name": "hunter2"}, rt.typ, "", false, 0).(map[string]any)
	if got["redacted_key_1"] != redactedValue || len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}

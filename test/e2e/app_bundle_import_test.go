package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const liveBundleSecret = "levelrail-test-secret-value-9f3a1c"

// liveExportBundle creates an app holding one plain value and one secret,
// then returns its compose export.
func liveExportBundle(t *testing.T, cp *liveCP, app string) []byte {
	t.Helper()
	cp.createApp(t, app, map[string]any{
		"env":     map[string]string{"GREETING": "hello"},
		"secrets": map[string]string{"API_TOKEN": liveBundleSecret},
	})
	cp.waitAppReady(t, app)
	code, body := cp.do(t, http.MethodGet, "/api/v1/apps/"+app+"/export?format=compose", "", nil)
	if code != http.StatusOK {
		t.Fatalf("export: status %d: %s", code, body)
	}
	return body
}

func TestAppBundleImport_Live(t *testing.T) {
	cp := startLiveCP(t)
	source, copyName := cp.name("bun-src"), cp.name("bun-new")
	bundle := liveExportBundle(t, cp, source)

	files := liveTarFiles(t, bytes.NewReader(bundle))
	if files["docker-compose.yml"] == "" {
		t.Fatalf("bundle has no docker-compose.yml: %v", files)
	}
	for name, content := range files {
		if strings.Contains(content, liveBundleSecret) {
			t.Errorf("bundle file %s holds the secret value", name)
		}
	}

	code, body := cp.do(t, http.MethodPost, "/api/v1/apps/import-bundle?name="+copyName+"&deploy=true", "application/x-tar", bundle)
	if code != http.StatusCreated {
		t.Fatalf("import: status %d: %s", code, body)
	}
	var imported struct {
		App          string   `json:"app"`
		Services     []any    `json:"services"`
		SecretsToSet []string `json:"secrets_to_set"`
		Deployed     bool     `json:"deployed"`
	}
	if err := json.Unmarshal(body, &imported); err != nil {
		t.Fatalf("decode import: %v: %s", err, body)
	}
	if imported.App != copyName || !imported.Deployed || len(imported.Services) == 0 {
		t.Fatalf("import = %s, want a deployed app named %s", body, copyName)
	}
	if !slices.ContainsFunc(imported.SecretsToSet, func(s string) bool { return strings.Contains(s, "API_TOKEN") }) {
		t.Errorf("secrets_to_set = %v, want API_TOKEN listed", imported.SecretsToSet)
	}
	liveEventually(t, liveDeployWait, "the imported app to run", func() (bool, string) {
		return liveRunningContainer(t, copyName) != "", "no container yet"
	})
	if liveRunningContainer(t, source) == "" {
		t.Error("import stopped the source app")
	}
}

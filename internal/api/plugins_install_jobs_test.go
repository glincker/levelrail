package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
)

func TestInstallJobRoutesNeedRootAndOrphansUseTheName(t *testing.T) {
	rt, db, admin := pluginRouter(t)
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy})
	readerCookie := sessionCookieForTest(t, rt, reader.ID)
	calls := []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/plugins/install-jobs", `{"source":"default","plugin_id":"example-notify"}`},
		{http.MethodGet, "/api/v1/plugins/install-jobs", ""},
		{http.MethodGet, "/api/v1/plugins/install-jobs/abc", ""},
		{http.MethodDelete, "/api/v1/plugins/ghost/orphans", ""},
	}
	for _, c := range calls {
		if anon := serveMobile(rt, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))); anon.Code != http.StatusUnauthorized {
			t.Errorf("%s %s anonymous = %d, want 401", c.method, c.path, anon.Code)
		}
		if rec := serveMobile(rt, authedRequest(t, readerCookie, c.method, c.path, c.body)); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as a non-root user = %d, want 403", c.method, c.path, rec.Code)
		}
	}
	// Orphans work without the marketplace: a stray directory goes, a bad id is refused.
	dir := filepath.Join(rt.plugins.DataDir(), "plugins", "ghost", "run")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	rec := serveMobile(rt, authedRequest(t, admin, http.MethodDelete, "/api/v1/plugins/ghost/orphans", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"files"`) {
		t.Fatalf("orphans = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Dir(dir)); err == nil {
		t.Fatal("the orphan directory is still there")
	}
	if rec := serveMobile(rt, authedRequest(t, admin, http.MethodDelete, "/api/v1/plugins/Bad_Id/orphans", "")); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad id = %d, want 400", rec.Code)
	}
}

func TestInstallJobRunsInTheBackgroundAndRollsBackAFailedStart(t *testing.T) {
	rt, db, admin := pluginRouter(t)
	// A short start budget keeps the failing start fast.
	rt.SetPluginManager(plugin.NewManager(plugin.NewSQLStore(db), idleContainers{}, PluginAuditor{DB: db}, plugin.Config{Namespace: "ns", DataDir: t.TempDir(), StartTimeout: 300 * time.Millisecond}, slog.New(slog.NewTextHandler(io.Discard, nil))))
	rootPub, rootPriv, _ := ed25519.GenerateKey(rand.Reader)
	pubPub, pubPriv, _ := ed25519.GenerateKey(rand.Reader)
	manifest := pluginManifestV("example-notify", "1.0.0", pluginTestDigest, "[read]")
	entry, err := plugin.BuildEntry([]byte(manifest), "https://plugins.example.com/p/plugin.yaml", plugin.Sign(pubPriv, []byte(manifest), pluginTestDigest), pubPub, plugin.Entry{Icon: "slack"})
	if err != nil {
		t.Fatal(err)
	}
	index, err := plugin.SignIndex(rootPriv, plugin.Index{
		Version: 1, GeneratedAt: time.Now().UTC().Format(time.RFC3339), Sequence: 1,
		PublisherKeys: []plugin.IndexKey{{KeyID: entry.PublisherKeyID, Name: "Example Org", PublicKey: base64.StdEncoding.EncodeToString(pubPub)}},
		Plugins:       []plugin.Entry{entry},
	})
	if err != nil {
		t.Fatal(err)
	}
	mk, err := plugin.NewMarketplace(plugin.NewSQLMarketStore(db), rt.plugins, "https://index.example.com/index.json", base64.StdEncoding.EncodeToString(rootPub), "0.13.0")
	if err != nil {
		t.Fatal(err)
	}
	mk.SetFetchers(
		func(context.Context, string, int64, string) (plugin.IndexFetchResult, error) {
			return plugin.IndexFetchResult{Body: index}, nil
		},
		func(context.Context, string, int64) ([]byte, error) { return []byte(manifest), nil },
	)
	rt.SetPluginMarketplace(mk)
	call := func(method, path, body string) (int, string) {
		rec := serveMobile(rt, authedRequest(t, admin, method, path, body))
		return rec.Code, rec.Body.String()
	}
	body, _ := json.Marshal(map[string]any{"source": "default", "plugin_id": "example-notify", "abilities": []string{"read"}, "trust_key_id": entry.PublisherKeyID})
	code, out := call(http.MethodPost, "/api/v1/plugins/install-jobs", string(body))
	var started struct{ ID, State string }
	if err := json.Unmarshal([]byte(out), &started); err != nil || code != http.StatusAccepted || started.ID == "" || started.State != "queued" {
		t.Fatalf("start = %d %s", code, out)
	}
	var job plugin.InstallJob
	deadline := time.Now().Add(20 * time.Second)
	for {
		_, out = call(http.MethodGet, "/api/v1/plugins/install-jobs/"+started.ID, "")
		if err := json.Unmarshal([]byte(out), &job); err != nil {
			t.Fatalf("job = %s", out)
		}
		if job.State == plugin.JobReady || job.State == plugin.JobFailed || job.State == plugin.JobRolledBack {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job never ended: %s", out)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The test runtime has no container, so the start step fails and everything is undone.
	if job.State != plugin.JobRolledBack || job.PluginID != "example-notify" || len(job.Steps) != 4 || job.Error == "" {
		t.Fatalf("job = %+v", job)
	}
	if code, out := call(http.MethodGet, "/api/v1/plugins", ""); code != http.StatusOK || strings.Contains(out, "example-notify") {
		t.Fatalf("a rolled back install left a plugin: %d %s", code, out)
	}
	if code, out := call(http.MethodGet, "/api/v1/plugins/install-jobs", ""); code != http.StatusOK || !strings.Contains(out, started.ID) {
		t.Fatalf("list = %d %s", code, out)
	}
	if code, _ := call(http.MethodGet, "/api/v1/plugins/install-jobs/nope", ""); code != http.StatusNotFound {
		t.Fatalf("unknown job = %d, want 404", code)
	}
}

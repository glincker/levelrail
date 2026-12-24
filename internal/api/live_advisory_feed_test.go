package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestAdvisoryFeedSettingAppliesLive(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	path := filepath.Join(t.TempDir(), "feed.json")
	if err := os.WriteFile(path, []byte(refreshTestFeed), 0o600); err != nil {
		t.Fatal(err)
	}
	put := func(key, value string, confirm bool) int {
		body, err := json.Marshal(map[string]any{"value": value, "confirm_weakening": confirm})
		if err != nil {
			t.Fatal(err)
		}
		return serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/runtime/"+key, string(body))).Code
	}
	for _, bad := range []string{"http://feed.example.com/a.json", "https://user:pw@feed.example.com/a.json", "feed.json", "/etc/../feed.json"} {
		if got := put(runtimesettings.KeyAdvisoryFeed, bad, true); got != http.StatusBadRequest {
			t.Errorf("feed %q = %d, want 400", bad, got)
		}
	}
	if got := put(runtimesettings.KeyAdvisoryFeedKey, "not-a-key", true); got != http.StatusBadRequest {
		t.Errorf("bad key = %d, want 400", got)
	}
	if got := put(runtimesettings.KeyAdvisoryFeed, path, false); got != http.StatusOK {
		t.Fatalf("first feed = %d", got)
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/security/advisories", ""))
	var res advisoryResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !res.Enabled || res.Source != path || res.Error != "" {
		t.Fatalf("advisories = %s (%v), want the saved feed without a restart", rec.Body, err)
	}
	if got := put(runtimesettings.KeyAdvisoryFeed, "", false); got != http.StatusBadRequest {
		t.Errorf("clearing the feed unconfirmed = %d, want 400", got)
	}
}

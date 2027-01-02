package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestFleetFeatureFlags_MatchesPerAppRouteAndHidesOtherTeams(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	now := time.Now()
	for _, app := range []string{appA, appB} {
		if err := f.db.SaveFeatureFlag(t.Context(), store.FeatureFlag{ID: "flag-" + app, Key: "key-" + app, Name: app,
			ServiceName: app, Enabled: true, RolloutPercentage: 100, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, path, ""))
		return rec
	}

	rec := get("/api/v1/apps-feature-flags")
	if rec.Code != http.StatusOK {
		t.Fatalf("fleet = %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Apps map[string]json.RawMessage `json:"apps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Apps) != 1 || got.Apps[appA] == nil {
		t.Fatalf("want only %s, got %s", appA, rec.Body.String())
	}
	single := get("/api/v1/apps/" + appA + "/flags")
	if want := strings.TrimSpace(single.Body.String()); string(got.Apps[appA]) != want {
		t.Fatalf("fleet = %s\nper app = %s", got.Apps[appA], want)
	}
}

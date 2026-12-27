package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func saveRegistryLogin(t *testing.T, db *store.DB, name, preset string, expires time.Time) {
	t.Helper()
	if err := db.SaveRegistryCredential(context.Background(), store.RegistryCredential{
		ID: "rc-" + name, Name: name, RegistryHost: "registry.example.com", Username: "bot",
		CreatedAt: time.Now().UTC().Format(time.RFC3339), ExpiresAt: &expires, Preset: preset,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAttentionRegistryLogins_WarningExpiredAndSkipped(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	now := time.Now()
	saveRegistryLogin(t, db, "soon", "", now.Add(5*24*time.Hour-time.Hour))
	saveRegistryLogin(t, db, "gone", "", now.Add(-time.Hour))
	saveRegistryLogin(t, db, "far", "", now.Add(3650*24*time.Hour))
	saveRegistryLogin(t, db, "auto", "ecr", now.Add(time.Hour))

	items := fetchFeed(t, rt, authedRequest(t, admin, http.MethodGet, "/api/v1/attention/feed", ""))
	rows := map[string]attention.Item{}
	for _, it := range rowsOfKind(items, attention.KindRegistryLoginExpiry) {
		rows[it.Subject] = it
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want soon and gone only", rows)
	}
	if it := rows["soon"]; it.Severity != attention.Warning || it.Params["days"] != "5" || it.Link != "/settings/registry-credentials" {
		t.Errorf("soon = %+v", it)
	}
	if it := rows["gone"]; it.Severity != attention.Critical {
		t.Errorf("gone = %+v, want critical", it)
	}
}

func TestAttentionRegistryLogins_HiddenFromTeamCallers(t *testing.T) {
	f := newTeamFixture(t)
	saveRegistryLogin(t, f.db, "soon", "", time.Now().Add(time.Hour))
	items := fetchFeed(t, f.rt, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, "/api/v1/attention/feed", ""))
	if got := rowsOfKind(items, attention.KindRegistryLoginExpiry); len(got) != 0 {
		t.Fatalf("team caller sees instance logins: %+v", got)
	}
}

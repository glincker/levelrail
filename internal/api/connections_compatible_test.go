package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// Reuse candidates need write:sensitive plus read access on each connection,
// and never name a secret.
func TestConnectionsCompatibleAuthz(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx := context.Background()
	bindingsMust(t, f.db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bt_aws", Name: "nightly", Provider: "aws", Region: "us-east-1", Bucket: "private-bucket", CreatedAt: "2026-01-01T00:00:00Z"}))
	const path = "/api/v1/connections/compatible?consumer=backup_target&provider=aws"

	root := testAdminTokenFor(t, f.db)
	rec := bindingsDo(t, f.rt, http.MethodGet, path, root, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("root = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Candidates []struct {
			Ref         string `json:"ref"`
			Preselected bool   `json:"preselected"`
		} `json:"candidates"`
	}
	bindingsMust(t, json.Unmarshal(rec.Body.Bytes(), &body))
	if len(body.Candidates) != 1 || body.Candidates[0].Ref != "backup:bt_aws" || !body.Candidates[0].Preselected {
		t.Fatalf("root candidates = %+v", body.Candidates)
	}
	for _, leak := range []string{store.BackupTargetSecretsKey("bt_aws"), "private-bucket", "secret_access_key"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("response leaks %q: %s", leak, rec.Body.String())
		}
	}

	reader := seedMatrixToken(t, f.db, "compat-reader", []string{AbilityRead, AbilityReadSensitive})
	if rec := bindingsDo(t, f.rt, http.MethodGet, path, reader, ""); rec.Code != http.StatusForbidden {
		t.Errorf("read only caller = %d, want 403", rec.Code)
	}

	// A team admin of another org holds no instance view, so gets no instance connection.
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(f.cookies[store.TeamRoleAdmin])
	rec = httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "bt_aws") {
		t.Errorf("team admin sees an instance connection: %s", rec.Body.String())
	}

	if rec := bindingsDo(t, f.rt, http.MethodGet, "/api/v1/connections/compatible?consumer=dns&provider=aws", root, ""); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown consumer = %d, want 400", rec.Code)
	}
}

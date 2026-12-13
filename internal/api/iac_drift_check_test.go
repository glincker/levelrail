package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/iac"
)

func TestIaCDriftDescriptionCountsOnly(t *testing.T) {
	t.Parallel()
	if got := iacDriftDescription(iacGitDrift{State: "differs", Summary: &iac.Summary{Create: 1, Update: 2}}); got != "live differs: 1 to create, 2 to update, 0 to delete" {
		t.Fatalf("differs: %q", got)
	}
	if got := iacDriftDescription(iacGitDrift{State: "missing"}); got != "file missing in repository" {
		t.Fatalf("missing: %q", got)
	}
}

func TestIaCDriftCheckRecordsVerdict(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.gitWriteback = fakeWriteConnector{p: &fakeWriteProvider{}}
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/iac/export", `{"repo":"a/b","path":"missing.txt"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("export: %d %s", rec.Code, rec.Body.String())
	}
	ctx := context.Background()
	targets, err := db.ListIaCExportTargets(ctx)
	if err != nil || len(targets) != 1 || targets[0].App != "web" || targets[0].Repo != "a/b" || targets[0].State != "" {
		t.Fatalf("recorded target: %+v %v", targets, err)
	}
	rt.CheckIaCDrift(ctx)
	targets, _ = db.ListIaCExportTargets(ctx)
	if len(targets) != 1 || targets[0].State != "missing" || targets[0].HeadSHA != "headsha1" || targets[0].CheckedAt.IsZero() {
		t.Fatalf("verdict not stored: %+v", targets)
	}
}

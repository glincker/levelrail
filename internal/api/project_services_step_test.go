package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestProjectDeployStepRedeploysAndRechecksAccess(t *testing.T) {
	rt, db := newTestRouter(t)
	seedExportProject(t, db, false)
	tok := seedMatrixToken(t, db, "stepper", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	newExec := func() *projectExecutor {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/projects/proj_x/deploy", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		return &projectExecutor{rt: rt, r: r, projectID: "proj_x"}
	}
	attempts := func() int {
		list, err := db.ListDeployAttempts(t.Context(), "web")
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}

	t.Run("deploy step redeploys the current image", func(t *testing.T) {
		if err := newExec().Deploy(t.Context(), "web"); err != nil {
			t.Fatalf("deploy step failed: %v", err)
		}
		list, err := db.ListDeployAttempts(t.Context(), "web")
		if err != nil || len(list) == 0 || list[0].Image != "acme/web:1" {
			t.Fatalf("attempts = %+v, err = %v, want one for acme/web:1", list, err)
		}
	})

	t.Run("undo skips an app the run did not change", func(t *testing.T) {
		before := attempts()
		ex := newExec()
		ex.before = map[string]string{"web": "acme/web:1"}
		if err := ex.Rollback(t.Context(), "web"); err != nil {
			t.Fatalf("undo: %v", err)
		}
		if got := attempts(); got != before {
			t.Fatalf("attempts = %d, want %d (no new deploy)", got, before)
		}
	})

	t.Run("a queued approval fails the step", func(t *testing.T) {
		rec := httptest.NewRecorder()
		writeJSON(rec, http.StatusAccepted, deployTriggerResult{PendingApproval: &deployApprovalResource{ID: "appr_1"}})
		if err := stepResult(rec, "web"); err == nil || !strings.Contains(err.Error(), "appr_1") {
			t.Fatalf("stepResult = %v, want pending approval error", err)
		}
	})

	t.Run("agent tokens are refused", func(t *testing.T) {
		ex := newExec()
		ex.r = ex.r.WithContext(withAgentName(ex.r.Context(), "bot"))
		if err := ex.Deploy(t.Context(), "web"); err == nil || !strings.Contains(err.Error(), "agent tokens") {
			t.Fatalf("Deploy as agent = %v, want refusal", err)
		}
	})

	t.Run("grant removed before the step refuses it", func(t *testing.T) {
		ex := newExec()
		attachTestPolicy(t, db, "step-deny", "Deny", "deploy", "app:web", store.PrincipalTypeToken, "stepper")
		err := ex.Deploy(t.Context(), "web")
		if err == nil || !strings.Contains(err.Error(), "no deploy access") {
			t.Fatalf("Deploy after deny = %v, want no deploy access", err)
		}
	})
}

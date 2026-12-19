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

	t.Run("deploy step sends the current image", func(t *testing.T) {
		err := newExec().Deploy(t.Context(), "web")
		if err != nil {
			t.Fatalf("deploy step failed: %v", err)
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

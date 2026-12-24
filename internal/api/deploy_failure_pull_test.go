package api

import (
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func TestRegistryPullDenied(t *testing.T) {
	done := time.Now()
	rolledOut := store.DeployAttempt{Status: store.DeployAttemptStatusSucceeded, FinishedAt: &done}
	refused := func(msg string) store.DeployAttempt {
		return store.DeployAttempt{Status: store.DeployAttemptStatusFailed, Error: msg}
	}
	cond := func(reason, msg string) []reconcile.Condition {
		return []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Reason: reason, Message: msg, LastTransitionTime: done.Add(time.Second)}}
	}
	long := strings.Repeat("very-long-name-", 30)
	pull := `create "` + long + `": docker: pull image "ghcr.io/` + long + `:1": unauthorized`
	for _, tc := range []struct {
		name  string
		a     store.DeployAttempt
		conds []reconcile.Condition
		want  bool
	}{
		{"pull refused during rollout, long names", rolledOut, cond("CreateFailed", pull), true},
		{"pull refused before rollout", refused(pull), nil, true},
		{"readiness failure logging 401", rolledOut, cond("ReadinessFailed", "401 Unauthorized"), false},
		{"refused snapshot", refused("snapshot before release: 403 forbidden"), nil, false},
		{"wrong tag", rolledOut, cond("CreateFailed", `docker: pull image "r/x:9": manifest unknown`), false},
		{"create failure that is not a pull", rolledOut, cond("CreateFailed", "permission denied"), false},
	} {
		if got := registryPullDenied(tc.a, tc.conds, true); got != tc.want {
			t.Errorf("%s: registryPullDenied() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

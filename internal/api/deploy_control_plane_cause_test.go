package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func TestControlPlaneCause(t *testing.T) {
	done := time.Now()
	failed := func(status, msg string) store.DeployAttempt {
		return store.DeployAttempt{Status: status, Error: msg}
	}
	rolled := store.DeployAttempt{Status: store.DeployAttemptStatusSucceeded, FinishedAt: &done}
	cond := func(reason, msg string) []reconcile.Condition {
		return []reconcile.Condition{{Reason: reason, Message: msg, LastTransitionTime: done.Add(time.Second)}}
	}
	tests := []struct {
		name  string
		a     store.DeployAttempt
		conds []reconcile.Condition
		want  string
	}{
		{"own error", failed(store.DeployAttemptStatusFailed, "docker: pull image x: toomanyrequests"), nil, failure.CodeRegistryRateLimited},
		{"nothing in the error", failed(store.DeployAttemptStatusFailed, "build: exit code: 1"), nil, ""},
		{"build output in the error", failed(store.DeployAttemptStatusFailed, "build: buildah: build failed: exit status 1: 429 Too Many Requests"), nil, ""},
		{"also a refused login", failed(store.DeployAttemptStatusFailed, "toomanyrequests, 401 unauthorized"), nil, ""},
		{"refused node", failed(store.DeployAttemptStatusRefused, "this node is out of room (disk): nothing started"), nil, failure.CodeNodeOutOfRoom},
		{"create failed", rolled, cond("CreateFailed", "docker: pull image x: toomanyrequests"), failure.CodeRegistryRateLimited},
		{"app output at readiness", rolled, cond("ReadinessFailed", "429 too many requests"), ""},
	}
	for _, tt := range tests {
		if got := controlPlaneCause(tt.a, tt.conds, true); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

package api

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestRollbackRestoresProcessesViaAPI(t *testing.T) {
	old := map[string]spec.Process{"worker": {Command: []string{"work", "v1"}}}
	cur := map[string]spec.Process{"worker": {Command: []string{"work", "v2"}}, "added": {Command: []string{"extra"}}}
	target := store.DeployAttempt{ID: "dep_old", Image: "nginx:0", ImageDigest: "sha256:aaa", DigestReason: store.DigestReasonResolved,
		Snapshot: store.DeployAttemptSnapshot{Processes: old, ProcessesRecorded: true}}
	tests := []struct {
		name, path, body string
		want             map[string]spec.Process
	}{
		{"rollback to deploy", "/api/v1/apps/web/deploys/dep_old/rollback", "", old},
		{"keeping config", "/api/v1/apps/web/deploys/dep_old/rollback?config=false", "", cur},
		{"image rollback", "/api/v1/apps/web/deploys", `{"image":"nginx:0","rollback":true}`, old},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := newSafetyRouter(t, inspectResolver{})
			seedTarget(t, db, target)
			if err := db.SaveServiceProcesses(context.Background(), "web", "nginx:1", cur); err != nil {
				t.Fatal(err)
			}
			rec := serve(rt, authedRequest(t, cookie, http.MethodPost, tc.path, tc.body))
			if rec.Code != http.StatusAccepted {
				t.Fatalf("rollback = %d %s", rec.Code, rec.Body.String())
			}
			got, err := db.GetServiceProcesses(context.Background(), "web")
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("processes = %+v, %v", got, err)
			}
			attempts, err := db.ListDeployAttempts(context.Background(), "web")
			if err != nil || !attempts[0].Snapshot.ProcessesRecorded || !reflect.DeepEqual(attempts[0].Snapshot.Processes, tc.want) {
				t.Fatalf("new attempt snapshot = %+v, %v", attempts[0].Snapshot, err)
			}
		})
	}
}

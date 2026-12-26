package levelrail

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminHelpersSendExpectedRequests(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + string(b)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	ctx := context.Background()
	cases := []struct {
		call func() (Object, error)
		want string
	}{
		{func() (Object, error) { return c.GetPendingChanges(ctx, "web") },
			`GET /api/v1/apps/web/pending-changes `},
		{func() (Object, error) { return c.ListPendingChanges(ctx) },
			`GET /api/v1/pending-changes `},
		{func() (Object, error) { return c.ApplyPendingChanges(ctx, "web") },
			`POST /api/v1/apps/web/apply-pending {}`},
		{func() (Object, error) { return c.CopyAlertRules(ctx, "web", []string{"api"}, true) },
			`POST /api/v1/apps/web/alerts/copy {"dry_run":true,"targets":["api"]}`},
		{func() (Object, error) { return c.PlanBackupTargetMove(ctx, "a", "b") },
			`POST /api/v1/backup-targets/a/move {"dry_run":true,"to":"b"}`},
		{func() (Object, error) { return c.MoveBackupTarget(ctx, "a", "b", "h") },
			`POST /api/v1/backup-targets/a/move {"plan_hash":"h","to":"b"}`},
		{func() (Object, error) { return c.GetNodePatchBatch(ctx) },
			`GET /api/v1/nodes/patch-batch `},
		{func() (Object, error) {
			return c.StartNodePatchBatch(ctx, []PatchBatchServer{{NodeID: "n1", PreviewID: "p1"}})
		}, `POST /api/v1/nodes/patch-batch {"confirm":true,"servers":[{"node_id":"n1","preview_id":"p1"}]}`},
		{func() (Object, error) { return c.StopNodePatchBatch(ctx) },
			`POST /api/v1/nodes/patch-batch/stop {}`},
		{func() (Object, error) { return c.GetNodeOSUpdates(ctx, "n1") },
			`GET /api/v1/nodes/n1/os-updates `},
		{func() (Object, error) { return c.SetNodeOSUpdates(ctx, "n1", false) },
			`PUT /api/v1/nodes/n1/os-updates {"enabled":false}`},
	}
	for _, tc := range cases {
		got = ""
		if _, err := tc.call(); err != nil {
			t.Fatalf("%s: %v", tc.want, err)
		}
		if got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

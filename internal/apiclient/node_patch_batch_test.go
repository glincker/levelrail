package apiclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNodePatchBatchRoutes(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		_, _ = w.Write([]byte(`{"batch":{"id":"b1","status":"running"}}`))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "t")
	ctx := context.Background()

	calls := []func() (*NodePatchBatch, error){
		func() (*NodePatchBatch, error) { return c.GetNodePatchBatch(ctx) },
		func() (*NodePatchBatch, error) {
			return c.StartNodePatchBatch(ctx, []NodePatchBatchTarget{{NodeID: "n1", PreviewID: "p1"}})
		},
		func() (*NodePatchBatch, error) { return c.StopNodePatchBatch(ctx) },
	}
	for _, call := range calls {
		b, err := call()
		if err != nil || b == nil || b.ID != "b1" {
			t.Fatalf("batch = %+v, err = %v", b, err)
		}
	}
	want := []string{
		"GET /api/v1/nodes/patch-batch ",
		`POST /api/v1/nodes/patch-batch {"confirm":true,"servers":[{"node_id":"n1","preview_id":"p1"}]}`,
		"POST /api/v1/nodes/patch-batch/stop ",
	}
	for i := range want {
		if len(got) <= i || strings.TrimSpace(got[i]) != strings.TrimSpace(want[i]) {
			t.Fatalf("requests = %q, want %q", got, want)
		}
	}
}

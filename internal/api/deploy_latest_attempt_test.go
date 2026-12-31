package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLatestAttemptCallersReadOneRow(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedDeployHistory(t, db, "web", 40)
	all, err := db.ListDeployAttempts(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	counter := &countingAttempts{DB: db}
	rt.deployAttempts = counter

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetPathValue("name", "web")
	if !rt.resolveLatestDeployID(httptest.NewRecorder(), req) || req.PathValue("deployId") != all[0].ID {
		t.Fatalf("latest id = %q, want %q", req.PathValue("deployId"), all[0].ID)
	}
	if rt.attemptSuperseded(ctx, all[0]) || !rt.attemptSuperseded(ctx, all[1]) {
		t.Fatal("only older attempts are superseded")
	}
	if got := rt.noFilterBaseline(ctx, "web", false); got != "" {
		t.Fatalf("baseline after a succeeded deploy = %q", got)
	}
	if got := rt.noFilterBaseline(ctx, "never-deployed", false); got != "" {
		t.Fatalf("baseline with no history = %q", got)
	}
	if n := counter.full.Load(); n != 0 {
		t.Fatalf("read the whole history %d times", n)
	}
}

package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRedeployPullMovesOnlyServerPinnedDigests(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:new"})
	ctx := context.Background()
	redeploy := func(image string) string {
		t.Helper()
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"`+image+`","pull":true}`))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("deploy %s = %d %s", image, rec.Code, rec.Body.String())
		}
		attempts, err := db.ListDeployAttempts(ctx, "web")
		if err != nil || len(attempts) == 0 {
			t.Fatalf("attempts: %v", err)
		}
		if err := db.FinishDeployAttempt(ctx, attempts[0].ID, store.DeployAttemptStatusSucceeded, attempts[0].StartedAt, ""); err != nil {
			t.Fatal(err)
		}
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		return svc.Image
	}

	const pinned = "nginx:latest@sha256:0000000000000000000000000000000000000000000000000000000000000000"
	if got := redeploy(pinned); got != pinned {
		t.Fatalf("operator pin = %q", got)
	}
	if got := redeploy(pinned); got != pinned {
		t.Fatalf("redeployed operator pin moved to %q", got)
	}

	rt.imageResolver = stubResolver{digest: "sha256:1111111111111111111111111111111111111111111111111111111111111111"}
	first := redeploy("nginx:latest")
	rt.imageResolver = stubResolver{digest: "sha256:2222222222222222222222222222222222222222222222222222222222222222"}
	if got := redeploy(first); got != "nginx:latest@sha256:2222222222222222222222222222222222222222222222222222222222222222" {
		t.Fatalf("server pin did not move: %q", got)
	}
}

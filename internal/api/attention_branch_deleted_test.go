package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBranchDeletedAttention(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	source := store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile"}
	if err := db.SaveGitSource(ctx, source); err != nil {
		t.Fatal(err)
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	abilities := []string{AbilityRead}

	rt.saveWebhookDelivery(ctx, "web", "github", "push", nil, true, true, http.StatusOK, nil, "", webhookDeliveryNote(productionBranchDeletedMessage("main")))
	items := rt.branchDeletedAttentionItems(req, abilities)
	if len(items) != 1 || items[0].Subject != "web" || items[0].Link != "/apps/web/source" {
		t.Fatalf("items = %+v, want one for web", items)
	}

	source.Branch = "trunk"
	if err := db.SaveGitSource(ctx, source); err != nil {
		t.Fatal(err)
	}
	if got := rt.branchDeletedAttentionItems(req, abilities); got != nil {
		t.Fatalf("changed branch did not clear: %+v", got)
	}

	source.Branch = "main"
	if err := db.SaveGitSource(ctx, source); err != nil {
		t.Fatal(err)
	}
	rt.saveWebhookDeliveryIDs(ctx, "web", "github", "push", nil, true, true, http.StatusAccepted, nil, "", "", "", "attempt-1")
	if got := rt.branchDeletedAttentionItems(req, abilities); got != nil {
		t.Fatalf("later deploy did not clear: %+v", got)
	}
}

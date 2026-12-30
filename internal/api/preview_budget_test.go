package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewBudget_HoldsNewPreviewAndStopsNothing(t *testing.T) {
	rt, _, secret, builder := setUpPreviewApp(t)
	db := previewDB(t, rt)
	memory, _ := previewResourceLimits(store.DefaultPreviewAppSettings("web"))
	// Room for two previews, not three.
	budget := strconv.FormatInt(previewMemoryBytes(memory)*5/2/(1<<20), 10)
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) {
		if k == "APP_PREVIEW_BUDGET_MEMORY_MIB" {
			return budget, true
		}
		return "", false
	})

	openPR(t, rt, secret, 1)
	openPR(t, rt, secret, 2)
	rec := openPR(t, rt, secret, 3)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "preview memory budget") {
		t.Fatalf("third open: status = %d, body = %q, want held by the budget", rec.Code, rec.Body.String())
	}
	got := previewPRs(t, rt)
	if got[1] != store.PreviewStatusActive || got[2] != store.PreviewStatusActive || got[3] != store.PreviewStatusLimitReached {
		t.Fatalf("previews = %v, want #1 and #2 active and #3 held", got)
	}
	if len(builder.calls) != 2 {
		t.Errorf("builder deployed %d times, want 2", len(builder.calls))
	}
	p, err := db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 3)
	if err != nil || !strings.Contains(p.StatusReason, runtimesettings.KeyPreviewBudgetMemoryMiB) {
		t.Fatalf("held row = %+v, err = %v, want a reason naming the setting", p, err)
	}

	sendPullRequestWebhook(rt, secret, githubPullRequestBody("synchronize", 1, "sha9", "main"))
	if got := previewPRs(t, rt); got[1] != store.PreviewStatusActive || len(builder.calls) != 3 {
		t.Fatalf("redeploy of a live preview: previews = %v, deploys = %d", got, len(builder.calls))
	}

	// The count cap may still replace its oldest: that frees the room the new one takes.
	rt.previewLimits = PreviewLimits{MaxPerApp: 2}
	openPR(t, rt, secret, 4)
	if got := previewPRs(t, rt); got[4] != store.PreviewStatusActive || got[2] != store.PreviewStatusActive {
		t.Fatalf("previews = %v, want #4 active in place of #1", got)
	}
}

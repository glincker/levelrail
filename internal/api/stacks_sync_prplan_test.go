package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

func TestPRPlanSynchronizeReportsOneCheckAndOneComment(t *testing.T) {
	body := []byte(`{"action":"synchronize","number":7,"pull_request":{"head":{"ref":"feat","sha":"0123456789abcdef0123456789abcdef01234567","repo":{"full_name":"o/r"}},"base":{"ref":"main","repo":{"full_name":"o/r"}}}}`)
	ev, err := webhook.ParsePullRequestEventForProvider(body, http.Header{})
	if err != nil || ev.Action != webhook.PullRequestSynchronize {
		t.Fatalf("parse: %v %v", ev.Action, err)
	}
	var creates, finishes, posts, edits int
	var last githubapp.CheckRunSpec
	var comment string
	d := prPlanDeps{
		maxRows: 25,
		plan: func(context.Context, store.StackSyncRecord, webhook.PullRequestEvent) (iac.Plan, error) {
			return iac.Plan{
				Changes: []iac.Change{{Kind: "app", Name: "web", Action: iac.ActionUpdate}},
				Summary: iac.Summary{Update: 1},
			}, nil
		},
		createCheck: func(_ context.Context, _ githubapp.CheckRunSpec) (func(context.Context, githubapp.CheckRunSpec) error, error) {
			creates++
			return func(_ context.Context, s githubapp.CheckRunSpec) error { finishes++; last = s; return nil }, nil
		},
		comment: func(_ context.Context, n int, marker, b string, create bool) error {
			if n != 7 || !strings.Contains(b, marker) {
				t.Errorf("comment target %d without marker", n)
			}
			if create {
				posts++
			} else {
				edits++
			}
			comment = b
			return nil
		},
	}
	runPRPlan(t.Context(), d, store.StackSyncRecord{StackName: "prod"}, ev)
	if creates != 1 || finishes != 1 || posts != 1 || last.Name != prPlanCheckName || last.Conclusion != "success" {
		t.Fatalf("creates=%d finishes=%d posts=%d spec=%+v", creates, finishes, posts, last)
	}
	if !strings.Contains(last.Title, "1 update") || !strings.Contains(comment, "| update | app/web |") || !strings.Contains(comment, "Nothing was applied") {
		t.Fatalf("summary %q comment %q", last.Title, comment)
	}
	ev.Action = webhook.PullRequestClosed
	runPRPlan(t.Context(), d, store.StackSyncRecord{StackName: "prod"}, ev)
	if creates != 1 || edits != 1 || !strings.Contains(comment, "closed") {
		t.Fatalf("close: creates=%d edits=%d %q", creates, edits, comment)
	}
}

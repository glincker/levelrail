package alerting

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSendApprovalOutcome(t *testing.T) {
	t.Parallel()
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	}))
	defer srv.Close()
	d := &DeployDispatcher{db: newTestDeployNotifyDB(t), client: srv.Client(), logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	info := ApprovalOutcomeInfo{ApprovalID: "appr_1", ServiceName: "web", Action: store.DeployApprovalActionDeploy,
		Status: store.DeployApprovalStatusRejected, DecidedBy: "Dana", Reason: "see https://example.com/private @everyone"}
	if err := d.SendApprovalOutcome(context.Background(), NotificationChannel{Kind: NotifyDiscord, NotifyURL: srv.URL}, info); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Deploy request rejected: web", "By Dana", "[url]", `"allowed_mentions":{"parse":[]}`} {
		if !strings.Contains(body, want) {
			t.Errorf("body misses %q: %s", want, body)
		}
	}
	if strings.Contains(body, "example.com/private") || strings.Contains(body, SlackApprovalActionApprove) {
		t.Errorf("body leaks a URL or carries buttons: %s", body)
	}
}

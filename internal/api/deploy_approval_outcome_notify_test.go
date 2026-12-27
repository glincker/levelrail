package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

type outcomeNotifier struct {
	sent chan alerting.ApprovalOutcomeInfo
}

func (n outcomeNotifier) SendApprovalRequest(context.Context, alerting.NotificationChannel, alerting.ApprovalRequestInfo) error {
	return nil
}

func (n outcomeNotifier) SendApprovalOutcome(_ context.Context, _ alerting.NotificationChannel, info alerting.ApprovalOutcomeInfo) error {
	n.sent <- info
	return errors.New("channel down")
}

func TestApprovalOutcomeNotices(t *testing.T) {
	rt, db, _ := newTestRouterForChatApprovals(t)
	ctx := context.Background()
	notifier := outcomeNotifier{sent: make(chan alerting.ApprovalOutcomeInfo, 4)}
	rt.approvalChatNotifier = notifier
	rt.notificationChannels = oneChatChannel{}

	save := func(id, expires string) store.DeployApproval {
		t.Helper()
		a := store.DeployApproval{ID: id, ServiceName: "web", Action: store.DeployApprovalActionDeploy, Image: "nginx:2",
			Status: store.DeployApprovalStatusPending, CreatedAt: "2026-10-01T00:00:00Z", ExpiresAt: expires}
		if err := db.SaveDeployApproval(ctx, a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	got := func() alerting.ApprovalOutcomeInfo {
		t.Helper()
		select {
		case info := <-notifier.sent:
			return info
		case <-time.After(10 * time.Second):
			t.Fatal("no outcome sent")
			return alerting.ApprovalOutcomeInfo{}
		}
	}

	save("appr_rej", "2099-01-01T00:00:00Z")
	if _, err := rt.rejectApproval(ctx, "appr_rej", store.PrincipalTypeUser, "u1", "Dana", "not today"); err != nil {
		t.Fatal(err)
	}
	if info := got(); info.Status != store.DeployApprovalStatusRejected || info.DecidedBy != "Dana" || info.Reason != "not today" {
		t.Fatalf("rejected info = %+v", info)
	}
	if a, err := db.GetDeployApproval(ctx, "appr_rej"); err != nil || a.Status != store.DeployApprovalStatusRejected {
		t.Fatalf("a failed send changed the decision: %q, %v", a.Status, err)
	}

	old := save("appr_old", "2026-10-02T00:00:00Z")
	rt.expireIfStale(ctx, old)
	if info := got(); info.Status != store.DeployApprovalStatusExpired || info.ApprovalID != "appr_old" {
		t.Fatalf("expired info = %+v", info)
	}
	// A second read of the stale row must not announce it again.
	rt.expireIfStale(ctx, old)
	select {
	case info := <-notifier.sent:
		t.Fatalf("sent twice: %+v", info)
	case <-time.After(200 * time.Millisecond):
	}
}

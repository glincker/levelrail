package api

import (
	"context"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

type recordingApprovalNotifier struct{ sent []string }

func (n *recordingApprovalNotifier) SendApprovalRequest(_ context.Context, c alerting.NotificationChannel, _ alerting.ApprovalRequestInfo) error {
	n.sent = append(n.sent, c.ID)
	return nil
}

func TestChatApprovalProjectScope(t *testing.T) {
	rt, db, adb := newTestRouterForChatApprovals(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"proj-a", "proj-b"} {
		must(db.SaveProject(ctx, store.Project{ID: p, Name: p, CreatedAt: "2026-10-01T00:00:00Z"}))
	}
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "svc-a", Image: "nginx:1", Port: 80}))
	must(db.UpdateServiceProject(ctx, "svc-a", "proj-a"))
	must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "db-b", Engine: store.EnginePostgres, Version: "16"}))
	must(db.UpdateDatabaseProject(ctx, "db-b", "proj-b"))
	for _, p := range []string{"", "proj-a", "proj-b"} {
		must(adb.SaveNotificationChannel(ctx, alerting.NotificationChannel{
			ID: "chn_" + p, Name: "chn_" + p, Kind: alerting.NotifySlack, NotifyURL: "https://hooks.slack.com/services/x",
			Enabled: true, InteractiveApprovals: true, InteractiveSecret: "s", ProjectID: p,
		}))
	}
	notifier := &recordingApprovalNotifier{}
	rt.approvalChatNotifier = notifier

	tests := []struct {
		name, target, action string
		allowed, denied      []string
	}{
		{"app", "svc-a", store.DeployApprovalActionDeploy, []string{"chn_", "chn_proj-a"}, []string{"chn_proj-b", "chn_gone"}},
		{"database move", "db-b", store.DeployApprovalActionMoveDatabase, []string{"chn_", "chn_proj-b"}, []string{"chn_proj-a"}},
		{"no owner", "gone", store.DeployApprovalActionDeploy, []string{"chn_"}, []string{"chn_proj-a", "chn_proj-b"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := store.DeployApproval{ID: "appr_" + tc.target, ServiceName: tc.target, Action: tc.action, Image: "nginx:2",
				Status: store.DeployApprovalStatusPending, CreatedAt: "2026-10-01T00:00:00Z", ExpiresAt: "2099-01-01T00:00:00Z"}
			if err := db.SaveDeployApproval(ctx, a); err != nil {
				t.Fatal(err)
			}
			notifier.sent = nil
			rt.notifyApprovalRequested(ctx, a)
			slices.Sort(notifier.sent)
			if !slices.Equal(notifier.sent, tc.allowed) {
				t.Errorf("sent to %v, want %v", notifier.sent, tc.allowed)
			}
			for _, channel := range tc.denied {
				for _, approve := range []bool{true, false} {
					if got := rt.decideChatApproval(ctx, approve, a.ID, channel, "x"); got != "deploy approval not found" {
						t.Errorf("%s approve=%v = %q", channel, approve, got)
					}
				}
			}
			got, err := db.GetDeployApproval(ctx, a.ID)
			if err != nil || got.Status != store.DeployApprovalStatusPending {
				t.Fatalf("status after denied clicks = %q, %v", got.Status, err)
			}
			rt.decideChatApproval(ctx, false, a.ID, tc.allowed[len(tc.allowed)-1], "x")
			got, err = db.GetDeployApproval(ctx, a.ID)
			if err != nil || got.Status != store.DeployApprovalStatusRejected {
				t.Errorf("status after allowed click = %q, %v", got.Status, err)
			}
		})
	}
}

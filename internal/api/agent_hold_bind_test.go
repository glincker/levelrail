package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentHoldApproveNeedsTheStateTheApproverSaw(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	h := holdFor(t, rt, token, "/api/v1/apps/devapp/deploys", `{}`)
	approve := "/api/v1/deploy-approvals/" + h.ApprovalID + "/approve"
	for name, body := range map[string]string{"missing": `{}`, "other": `{"state_digest":"abc"}`} {
		if r := apiDo(t, rt, admin, "POST", approve, body); r.Code != http.StatusConflict {
			t.Errorf("%s digest = %d %s, want 409", name, r.Code, r.Body.String())
		}
	}
	if a, err := db.GetDeployApproval(context.Background(), h.ApprovalID); err != nil || a.Status != store.DeployApprovalStatusPending {
		t.Fatalf("after refusals = %+v, %v, want pending", a, err)
	}
	if r := approveHold(t, rt, admin, h.ApprovalID); r.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", r.Code, r.Body.String())
	}
}

func TestReleasedWriteFailsWhenTheAppMovesAfterTheCompare(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "solo", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	req := agentRequest{ResourceKind: "app", ResourceName: "solo"}
	approved, err := rt.agentHoldState(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/apps/solo/stop", nil)
	rt.guardReleasedWrites(r, req, heldSubjectsOf(req, nil), approved)

	// Someone else changes the app between the release and the handler's write.
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "solo", Image: "img:v2", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceSuspended(r.Context(), "solo", true); !errors.Is(err, store.ErrHeldStateMoved) || !strings.Contains(err.Error(), "image") {
		t.Fatalf("stop after move = %v, want ErrHeldStateMoved naming image", err)
	}
	if got := classifyError(db.UpdateServiceSuspended(r.Context(), "solo", true)); got == nil || got.status != http.StatusConflict || got.Code != "plan_stale" {
		t.Fatalf("classified = %+v, want 409 plan_stale", got)
	}
}

func TestAgentHoldStateCoversDatabaseProjectCreateAndPromoteTarget(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.SaveProject(ctx, store.Project{ID: "proj_s", Name: "s"}))
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "src", Image: "img:v1", Port: 3000}))
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "dst", Image: "img:v1", Port: 3000}))

	for name, tc := range map[string]struct {
		req    agentRequest
		body   string
		change func() error
		want   string
	}{
		"database": {
			req:  agentRequest{ResourceKind: "database", ResourceName: "pg"},
			want: "database",
			change: func() error {
				return db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16"})
			},
		},
		"project": {
			req:    agentRequest{ProjectPathID: "proj_s"},
			want:   "apps",
			change: func() error { return db.UpdateServiceProject(ctx, "src", "proj_s") },
		},
		"create": {
			req:  agentRequest{Method: http.MethodPost, Pattern: createAppPattern},
			body: `{"name":"fresh"}`,
			want: "app",
			change: func() error {
				return db.SaveDesiredService(ctx, store.DesiredService{Name: "fresh", Image: "img:v1", Port: 3000})
			},
		},
		"promote target": {
			req:  agentRequest{ResourceKind: "app", ResourceName: "src", Pattern: promoteAppPattern},
			body: `{"to":"env_dev","target":"dst"}`,
			want: "target dst image",
			change: func() error {
				return db.SaveDesiredService(ctx, store.DesiredService{Name: "dst", Image: "img:v9", Port: 3000})
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := heldSubjectsOf(tc.req, []byte(tc.body))
			held, err := rt.heldStateOf(ctx, tc.req, s)
			must(err)
			if held == "" {
				t.Fatal("no state for this hold")
			}
			must(tc.change())
			// Approval recomputes from the stored state alone.
			now, err := rt.currentHeldState(ctx, store.DeployApproval{ServiceName: tc.req.ResourceName, HeldState: held})
			must(err)
			if got := heldStateMoved(held, now); !slices.Contains(got, tc.want) {
				var parts map[string]string
				_ = json.Unmarshal([]byte(held), &parts)
				t.Fatalf("moved = %v, want %q (held parts %v)", got, tc.want, parts)
			}
		})
	}
}

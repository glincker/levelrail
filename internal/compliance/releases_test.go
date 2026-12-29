package compliance

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/store/storetest"
)

func TestReleaseSection_SaysWhatIsMissing(t *testing.T) {
	ctx := context.Background()
	db := storetest.Open(t)
	svc := newTestService(t, db, nil)
	now := time.Now().UTC()
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "att_1", ServiceName: "web", Image: "web:1",
		Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, "att_1", store.DeployAttemptStatusSucceeded, now, ""); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := svc.writeReleases(ctx, &buf, now.Add(-time.Hour), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var got releaseFile
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []string{partSBOM, partScan, partProvenance, partApprover}
	if len(got.Releases) != 1 || !slices.Equal(got.Releases[0].Missing, want) {
		t.Fatalf("releases = %+v, want one missing %v", got.Releases, want)
	}
}

func TestMatchApprovers_OnlyTheReleasedAttempt(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	approval := func(id string) store.DeployApproval {
		return store.DeployApproval{ID: id, Action: store.DeployApprovalActionDeploy, ServiceName: "web", Image: "web:1",
			ApprovedByName: "dana", CreatedAt: at.Format(time.RFC3339Nano), DecidedAt: at.Add(time.Hour).Format(time.RFC3339Nano)}
	}
	attempt := func(id string, after time.Duration) store.DeployAttempt {
		return store.DeployAttempt{ID: id, ServiceName: "web", Image: "web:1", StartedAt: at.Add(after)}
	}
	outside := []store.DeployAttempt{attempt("before", -time.Minute), attempt("redeploy", 2*time.Hour)}

	tests := []struct {
		name      string
		attempts  []store.DeployAttempt
		approvals []store.DeployApproval
		want      string
	}{
		{"the attempt applied", append([]store.DeployAttempt{attempt("applied", time.Minute)}, outside...), []store.DeployApproval{approval("apr_1")}, "applied"},
		{"only a later redeploy", outside, []store.DeployApproval{approval("apr_1")}, ""},
		{"two possible attempts", []store.DeployAttempt{attempt("a", time.Minute), attempt("b", 2*time.Minute)}, []store.DeployApproval{approval("apr_1")}, ""},
		{"two possible approvals", []store.DeployAttempt{attempt("a", time.Minute)}, []store.DeployApproval{approval("apr_1"), approval("apr_2")}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := matchApprovers(tt.attempts, tt.approvals)
			if tt.want == "" && len(got) != 0 || tt.want != "" && (len(got) != 1 || got[tt.want] == nil) {
				t.Fatalf("approvers = %+v, want %q", got, tt.want)
			}
		})
	}
}

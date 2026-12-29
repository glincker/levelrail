package dbbranch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/fssnapshot"
)

type stubDetector struct {
	target fssnapshot.Target
	err    error
}

func (s stubDetector) Detect(context.Context, string) (fssnapshot.Target, error) {
	return s.target, s.err
}

func TestPlanSnapshot(t *testing.T) {
	zfs := stubDetector{target: fssnapshot.Target{Kind: fssnapshot.KindZFS}}
	plain := stubDetector{err: fssnapshot.ErrUnsupported}
	parent := SnapshotParent{Engine: "postgres", DataPath: "/data/db"}
	cases := []struct {
		name       string
		detector   stubDetector
		parent     SnapshotParent
		eligible   bool
		wantReason string
	}{
		{"not ZFS or Btrfs, or a shared dataset", plain, parent, false, "not its own ZFS dataset"},
		{"remote node", zfs, SnapshotParent{Engine: "postgres", DataPath: "/data/db", Remote: true}, false, "another node"},
		{"unsupported engine", zfs, SnapshotParent{Engine: "clickhouse", DataPath: "/data/db"}, false, "this engine"},
		{"unknown volume", zfs, SnapshotParent{Engine: "postgres"}, false, "not known"},
		{"eligible", zfs, parent, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlanSnapshot(context.Background(), tc.detector, tc.parent)
			if err != nil {
				t.Fatalf("plan: %v", err)
			}
			if got.Eligible != tc.eligible || !strings.Contains(got.Reason, tc.wantReason) {
				t.Errorf("plan = %+v", got)
			}
			if tc.eligible && got.Kind != fssnapshot.KindZFS {
				t.Errorf("kind = %q", got.Kind)
			}
		})
	}
}

func TestPlanSnapshot_KeepsTheDetectorReason(t *testing.T) {
	denied := stubDetector{err: fmt.Errorf("%w (zfs list: permission denied)", fssnapshot.ErrUnsupported)}
	got, err := PlanSnapshot(context.Background(), denied, SnapshotParent{Engine: "postgres", DataPath: "/data/db"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if got.Eligible || !strings.Contains(got.Reason, "permission denied") {
		t.Errorf("plan = %+v", got)
	}
}

func TestPlanSnapshot_DetectorFailureIsAnError(t *testing.T) {
	broken := stubDetector{err: errors.New("boom")}
	_, err := PlanSnapshot(context.Background(), broken, SnapshotParent{Engine: "postgres", DataPath: "/data/db"})
	if err == nil {
		t.Fatal("want an error")
	}
}

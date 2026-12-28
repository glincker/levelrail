package dbbranch

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/fssnapshot"
)

// VolumeDetector reports whether a directory can be snapshotted on its own.
type VolumeDetector interface {
	Detect(ctx context.Context, path string) (fssnapshot.Target, error)
}

// SnapshotParent is what the snapshot plan needs to know about the parent database.
type SnapshotParent struct {
	Engine string
	// DataPath is the host directory of the data volume.
	DataPath string
	// Remote is a parent on another node, whose filesystem this server cannot inspect.
	Remote bool
}

// SnapshotPlan says whether a branch could be taken from a filesystem snapshot, and why not.
type SnapshotPlan struct {
	Eligible bool   `json:"eligible"`
	Kind     string `json:"kind,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

func ineligible(reason string) SnapshotPlan { return SnapshotPlan{Reason: reason} }

// PlanSnapshot checks eligibility only. It takes no snapshot.
func PlanSnapshot(ctx context.Context, d VolumeDetector, p SnapshotParent) (SnapshotPlan, error) {
	// ref: 9d8d6b657d97
	if !CapabilityFor(p.Engine, Hints{}).FastPath {
		return ineligible("this engine has no branch path that starts from a data volume"), nil
	}
	if p.Remote {
		return ineligible("the database runs on another node, so its filesystem cannot be checked from here"), nil
	}
	if p.DataPath == "" {
		return ineligible("the data volume of this database is not known"), nil
	}
	target, err := d.Detect(ctx, p.DataPath)
	if errors.Is(err, fssnapshot.ErrUnsupported) {
		reason := "the data volume is not its own ZFS dataset or Btrfs subvolume"
		if err.Error() != fssnapshot.ErrUnsupported.Error() {
			reason += ": " + err.Error()
		}
		return ineligible(reason), nil
	}
	if err != nil {
		return SnapshotPlan{}, fmt.Errorf("dbbranch: check data volume: %w", err)
	}
	return SnapshotPlan{Eligible: true, Kind: target.Kind}, nil
}

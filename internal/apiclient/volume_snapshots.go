package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// VolumeSnapshot is one instant snapshot.
type VolumeSnapshot struct {
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// VolumeSnapshots matches internal/api's volumeSnapshotsResource.
type VolumeSnapshots struct {
	Supported bool             `json:"supported"`
	Reason    string           `json:"reason,omitempty"`
	Kind      string           `json:"kind,omitempty"`
	Snapshots []VolumeSnapshot `json:"snapshots"`
}

// VolumeRollbackPreview is what a rollback would destroy and who must stop.
type VolumeRollbackPreview struct {
	Destroys []string `json:"destroys"`
	UsedBy   []string `json:"used_by"`
}

func snapshotsPath(volume string) string {
	// ref: ab74e3fbe1b2
	return "/api/v1/system/volumes/" + url.PathEscape(volume) + "/fs-snapshots"
}

// ListVolumeSnapshots lists a volume's snapshots.
func (c *Client) ListVolumeSnapshots(ctx context.Context, volume string) (VolumeSnapshots, error) {
	return getJSON[VolumeSnapshots](ctx, c, snapshotsPath(volume))
}

// CreateVolumeSnapshot takes a snapshot now.
func (c *Client) CreateVolumeSnapshot(ctx context.Context, volume string) (VolumeSnapshot, error) {
	var out VolumeSnapshot
	err := c.do(ctx, http.MethodPost, snapshotsPath(volume), nil, &out)
	return out, err
}

// PreviewVolumeRollback previews a rollback.
func (c *Client) PreviewVolumeRollback(ctx context.Context, volume, snapshot string) (VolumeRollbackPreview, error) {
	return getJSON[VolumeRollbackPreview](ctx, c, snapshotsPath(volume)+"/"+url.PathEscape(snapshot)+"/rollback")
}

// RollbackVolume puts the volume back. confirm is the volume name, destroys the list the preview showed.
func (c *Client) RollbackVolume(ctx context.Context, volume, snapshot, confirm string, destroys []string) error {
	return c.do(ctx, http.MethodPost, snapshotsPath(volume)+"/"+url.PathEscape(snapshot)+"/rollback",
		map[string]any{"confirm": confirm, "destroys": destroys}, nil)
}

// VolumePrunePlan is what a snapshot cleanup removes.
type VolumePrunePlan struct {
	Snapshots []string `json:"snapshots"`
	Replaced  []string `json:"replaced"`
}

// PreviewVolumePrune lists what keeping keep snapshots would delete.
func (c *Client) PreviewVolumePrune(ctx context.Context, volume string, keep int) (VolumePrunePlan, error) {
	return getJSON[VolumePrunePlan](ctx, c, snapshotsPath(volume)+"/prune?keep="+strconv.Itoa(keep))
}

// PruneVolumeSnapshots deletes exactly plan. confirm is the volume name.
func (c *Client) PruneVolumeSnapshots(ctx context.Context, volume string, keep int, confirm string, plan VolumePrunePlan) error {
	return c.do(ctx, http.MethodPost, snapshotsPath(volume)+"/prune",
		map[string]any{"keep": keep, "confirm": confirm, "snapshots": plan.Snapshots, "replaced": plan.Replaced}, nil)
}

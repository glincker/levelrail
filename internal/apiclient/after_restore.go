package apiclient

import (
	"context"
	"net/http"
	"slices"
	"time"
)

const afterRestorePath = "/api/v1/system/after-restore"

// AfterRestoreVolume mirrors internal/orphans.ReviewVolume.
type AfterRestoreVolume struct {
	Type   string `json:"type"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// AfterRestoreItem mirrors internal/orphans.ReviewItem: a container the restored database does not know.
type AfterRestoreItem struct {
	Name          string               `json:"name"`
	ContainerID   string               `json:"container_id"`
	ServerID      string               `json:"server_id"`
	App           string               `json:"app,omitempty"`
	Database      string               `json:"database,omitempty"`
	Main          bool                 `json:"main"`
	Reason        string               `json:"reason"`
	Image         string               `json:"image"`
	Running       bool                 `json:"running"`
	CreatedAt     *time.Time           `json:"created_at,omitempty"`
	OnlyCopy      bool                 `json:"only_copy,omitempty"`
	PlacedOn      string               `json:"placed_on,omitempty"`
	Kept          bool                 `json:"kept"`
	KeptAt        *time.Time           `json:"kept_at,omitempty"`
	KeptBy        string               `json:"kept_by,omitempty"`
	DetailsKnown  bool                 `json:"details_known"`
	Ports         []int                `json:"ports"`
	Volumes       []AfterRestoreVolume `json:"volumes"`
	VariableNames []string             `json:"variable_names,omitempty"`
}

// AfterRestoreReview mirrors internal/orphans.Review.
type AfterRestoreReview struct {
	State       string             `json:"state"`
	ReviewID    string             `json:"review_id,omitempty"`
	Kind        string             `json:"kind,omitempty"`
	BackupAt    *time.Time         `json:"backup_at,omitempty"`
	RestoredAt  *time.Time         `json:"restored_at,omitempty"`
	Problem     string             `json:"problem,omitempty"`
	Items       []AfterRestoreItem `json:"items"`
	Undecided   int                `json:"undecided"`
	Unreachable []string           `json:"unreachable,omitempty"`
	EndedMoves  []AfterRestoreMove `json:"ended_moves,omitempty"`
}

// AfterRestoreMove mirrors internal/store.RestoreEndedMove: a move between servers the restore ended.
type AfterRestoreMove struct {
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	FromServerID string `json:"from_server_id"`
	ToServerID   string `json:"to_server_id"`
	Stopped      bool   `json:"stopped"`
}

// AfterRestoreRef names one container exactly as the list showed it.
type AfterRestoreRef struct {
	ServerID    string `json:"server_id"`
	Name        string `json:"name"`
	ContainerID string `json:"container_id"`
}

// GetAfterRestore calls GET /api/v1/system/after-restore.
func (c *Client) GetAfterRestore(ctx context.Context) (AfterRestoreReview, error) {
	// ref: 4d192c69e2cc
	return getJSON[AfterRestoreReview](ctx, c, afterRestorePath)
}

// afterRestoreKeepBatch is the most containers the server takes in one request.
const afterRestoreKeepBatch = 500

// KeepAfterRestore calls POST /api/v1/system/after-restore/keep, in several requests for a long list.
// What an earlier request kept stays kept when a later one fails.
func (c *Client) KeepAfterRestore(ctx context.Context, items []AfterRestoreRef) error {
	for part := range slices.Chunk(items, afterRestoreKeepBatch) {
		if err := c.do(ctx, http.MethodPost, afterRestorePath+"/keep", map[string]any{"items": part}, nil); err != nil {
			return err
		}
	}
	return nil
}

// RemoveAfterRestore calls POST /api/v1/system/after-restore/containers/{name}/remove. confirm repeats the name.
func (c *Client) RemoveAfterRestore(ctx context.Context, ref AfterRestoreRef, confirm string) error {
	body := map[string]string{"server_id": ref.ServerID, "container_id": ref.ContainerID, "confirm": confirm}
	return c.do(ctx, http.MethodPost, afterRestorePath+"/containers/"+PathEscape(ref.Name)+"/remove", body, nil)
}

// FinishAfterRestore calls POST /api/v1/system/after-restore/done for the list with reviewID.
func (c *Client) FinishAfterRestore(ctx context.Context, reviewID string) (AfterRestoreReview, error) {
	var out AfterRestoreReview
	err := c.do(ctx, http.MethodPost, afterRestorePath+"/done", map[string]string{"review_id": reviewID}, &out)
	return out, err
}

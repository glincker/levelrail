package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// KeepFilesHoldPrefix marks a maintenance hold of a run that copies files out of an app's container.
// That container can be the only place the files exist, so nothing may replace it while the hold is set.
const KeepFilesHoldPrefix = "keep-files:"

// KeepFilesHeldReason is what a refused change of a held app says.
const KeepFilesHeldReason = "files of this app are being moved from its container to a volume, and a change now could delete them: finish that in the app under Config, Volumes first (CLI: apps unsaved)"

// KeepFilesHold is what is needed to finish or undo such a run, also after a restart of the control plane.
type KeepFilesHold struct {
	ContainerID string          `json:"container"`
	Container   string          `json:"name"`
	Volumes     []ServiceVolume `json:"volumes"`
	// Copied is set once every volume was compared with the stopped container.
	Copied bool `json:"copied,omitempty"`
	// Started is when the container last started. A later start means it may hold newer files than the copy.
	Started time.Time `json:"started"`
}

// Value is the text stored as the app's maintenance hold.
func (h KeepFilesHold) Value() (string, error) {
	// ref: 69030a997c76
	raw, err := json.Marshal(h)
	if err != nil {
		return "", fmt.Errorf("store: write keep files hold: %w", err)
	}
	return KeepFilesHoldPrefix + string(raw), nil
}

// HeldForKeepFiles reports whether such a run holds the app. An unreadable hold still holds it.
func HeldForKeepFiles(svc DesiredService) bool {
	return strings.HasPrefix(svc.MaintenanceHold, KeepFilesHoldPrefix)
}

// ParseKeepFilesHold reads the hold of svc. ok is false when there is none or it cannot be read.
func ParseKeepFilesHold(svc DesiredService) (h KeepFilesHold, ok bool) {
	raw, found := strings.CutPrefix(svc.MaintenanceHold, KeepFilesHoldPrefix)
	if !found || json.Unmarshal([]byte(raw), &h) != nil || h.ContainerID == "" || h.Container == "" || len(h.Volumes) == 0 {
		return KeepFilesHold{}, false
	}
	return h, true
}

// ListKeepFilesVolumes names the volumes of every held app.
func (db *DB) ListKeepFilesVolumes(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT maintenance_hold FROM desired_services WHERE maintenance_hold LIKE ?`, KeepFilesHoldPrefix+"%")
	if err != nil {
		return nil, fmt.Errorf("store: list held volumes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var svc DesiredService
		if err := rows.Scan(&svc.MaintenanceHold); err != nil {
			return nil, fmt.Errorf("store: list held volumes: %w", err)
		}
		out = append(out, KeepFilesVolumes(svc)...)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list held volumes: %w", err)
	}
	return out, nil
}

// KeepFilesVolumes names the volumes a held run filled. Clean-ups must leave them alone.
func KeepFilesVolumes(svc DesiredService) []string {
	h, _ := ParseKeepFilesHold(svc)
	names := make([]string, 0, len(h.Volumes))
	for _, v := range h.Volumes {
		names = append(names, v.Name)
	}
	return names
}

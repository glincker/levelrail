package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// AuditActionRetentionRemoved marks one scheduled prune that removed many backups; its Detail is a PruneNotice.
const AuditActionRetentionRemoved = "backup.retention_removed"

// PruneNotice says how many backups one scheduled prune removed from a resource, and by which rule.
type PruneNotice struct {
	Database string `json:"database,omitempty"`
	App      string `json:"app,omitempty"`
	Volume   string `json:"volume,omitempty"`
	Count    int    `json:"count"`
	Keep     int    `json:"keep,omitempty"`
	Before   string `json:"before,omitempty"`
	Daily    int    `json:"daily,omitempty"`
	Weekly   int    `json:"weekly,omitempty"`
	Monthly  int    `json:"monthly,omitempty"`
}

// PruneAuditor stores the record of a large prune.
type PruneAuditor interface {
	SaveAuditEntry(ctx context.Context, e store.AuditEntry) error
}

// Resource names what was pruned.
func (n PruneNotice) Resource() string {
	// ref: e8f6aef3bb5c
	if n.Database != "" {
		return n.Database
	}
	return volumeScheduleKey(n.App, n.Volume)
}

// Rule describes the retention that applied.
func (n PruneNotice) Rule() string {
	var parts []string
	if n.Daily+n.Weekly+n.Monthly > 0 {
		parts = append(parts, fmt.Sprintf("keep %d daily, %d weekly, %d monthly", n.Daily, n.Weekly, n.Monthly))
	}
	if n.Keep > 0 {
		parts = append(parts, fmt.Sprintf("keep the newest %d", n.Keep))
	}
	if n.Before != "" {
		parts = append(parts, "remove backups from before "+n.Before)
	}
	return strings.Join(parts, "; ")
}

// AuditEntry is the stored form of n.
func (n PruneNotice) AuditEntry(at time.Time) (store.AuditEntry, error) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		return store.AuditEntry{}, err
	}
	detail, err := json.Marshal(n)
	if err != nil {
		return store.AuditEntry{}, fmt.Errorf("encode prune notice: %w", err)
	}
	path := "/api/v1/databases/" + url.PathEscape(n.Database) + "/backups"
	if n.Database == "" {
		path = "/api/v1/apps/" + url.PathEscape(n.App) + "/volumes/" + url.PathEscape(n.Volume) + "/backups"
	}
	return store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "backup-scheduler", ActorName: "backup retention",
		Method: "DELETE", Path: path, StatusCode: 200, CreatedAt: store.FormatAuditTime(at), ClientKind: "system",
		Action: AuditActionRetentionRemoved, Detail: string(detail),
	}, nil
}

// addRule adds what the count and age rule removed after a tiered policy ran.
func (n *PruneNotice) addRule(removed, keep int, olderThan time.Time) {
	n.Count += removed
	n.Keep = keep
	if !olderThan.IsZero() {
		n.Before = olderThan.UTC().Format(time.RFC3339)
	}
}

// notePrune logs and records a prune that removed more backups than the setting allows without a notice.
func (s *Scheduler) notePrune(ctx context.Context, n PruneNotice) {
	if s.PruneNoticeAbove == nil || n.Count <= s.PruneNoticeAbove(ctx) {
		return
	}
	s.log().Warn("backup: scheduled retention removed many backups",
		slog.String("resource", n.Resource()), slog.Int("deleted", n.Count), slog.String("rule", n.Rule()))
	if s.PruneAudit == nil {
		return
	}
	entry, err := n.AuditEntry(s.now())
	if err == nil {
		err = s.PruneAudit.SaveAuditEntry(ctx, entry)
	}
	if err != nil {
		s.log().Error("backup: record large retention prune failed", slog.String("resource", n.Resource()), slog.String("error", err.Error()))
	}
}

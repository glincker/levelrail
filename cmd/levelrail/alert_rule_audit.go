package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

const auditActionRuleAutoDisabled = "alert.rule.auto_disabled"

func auditRuleAutoDisabled(db *store.DB, logger *slog.Logger) func(context.Context, alerting.Rule, string, string) {
	// ref: 66b98c50a4b5
	return func(ctx context.Context, r alerting.Rule, app, reason string) {
		id, err := store.NewAuditEntryID()
		if err != nil {
			logger.Warn("alerting: audit entry id", slog.String("rule_id", r.ID), slog.String("error", err.Error()))
			return
		}
		body, _ := json.Marshal(map[string]string{"rule_id": r.ID, "rule": r.Name, "app": app, "why": reason})
		entry := store.AuditEntry{
			ID: id, ActorType: "system", ActorID: "alerting", ActorName: "alerting", Ability: "write",
			Method: "PUT", Path: "/api/v1/apps/" + app + "/alerts/" + r.ID, StatusCode: 200,
			CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: auditActionRuleAutoDisabled, Detail: string(body),
		}
		if err := db.SaveAuditEntry(ctx, entry); err != nil {
			logger.Warn("alerting: audit write failed", slog.String("rule_id", r.ID), slog.String("error", err.Error()))
		}
	}
}

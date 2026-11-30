package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const auditActionBackupAutoProtect = "backup.auto_protect"

// autoProtectPlan is the schedule a new resource would get; ok is false when the policy is off or unusable.
type autoProtectPlan struct {
	targetID   string
	schedule   string
	retain     int
	retainDays int
}

// autoProtectPolicy resolves the standing policy. Every failure means "do nothing": the policy
// only ever adds a schedule, so a doubtful state must never guess.
func (rt *Router) autoProtectPolicy(ctx context.Context) (autoProtectPlan, bool) {
	if rt.runtimeSettings == nil || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyBackupAutoProtect) {
		return autoProtectPlan{}, false
	}
	target := rt.runtimeSettings.String(ctx, runtimesettings.KeyBackupAutoProtectTarget)
	if target == "" || rt.backupTargets == nil {
		return autoProtectPlan{}, false
	}
	if _, err := rt.backupTargets.GetBackupTarget(ctx, target); err != nil {
		rt.logger.Warn("api: backup auto protect: target unavailable, skipping", slog.String("target_id", target), slog.String("error", err.Error()))
		return autoProtectPlan{}, false
	}
	d := currentBackupDefaults()
	// A zero or negative cap would keep backups forever, so fall back to the bounded defaults.
	if d.Retain <= 0 {
		d.Retain = fallbackBackupRetain
	}
	if d.RetainDays <= 0 {
		d.RetainDays = fallbackBackupDays
	}
	if err := cronexpr.Validate(d.Schedule, time.UTC, time.Now()); err != nil {
		rt.logger.Warn("api: backup auto protect: default schedule invalid, skipping", slog.String("error", err.Error()))
		return autoProtectPlan{}, false
	}
	return autoProtectPlan{targetID: target, schedule: d.Schedule, retain: d.Retain, retainDays: d.RetainDays}, true
}

// autoProtectDatabase schedules a backup for a database that was just created without one.
func (rt *Router) autoProtectDatabase(ctx context.Context, name, engine string) {
	p, ok := rt.autoProtectPolicy(ctx)
	if !ok || !store.EngineSupportsBackups(engine) {
		return
	}
	item := protectPlanItem{Kind: store.BackupResourceKindDatabase, Name: name}
	rt.autoProtectApply(ctx, p, item)
}

// autoProtectNewVolumes schedules backups for volumes of services that did not exist before this write.
func (rt *Router) autoProtectNewVolumes(ctx context.Context, previous, next []store.DesiredService) {
	known := make(map[string]bool, len(previous))
	for _, s := range previous {
		known[s.Name] = true
	}
	var p autoProtectPlan
	resolved := false
	for _, svc := range next {
		if known[svc.Name] || len(svc.Volumes) == 0 {
			continue
		}
		if !resolved {
			var ok bool
			if p, ok = rt.autoProtectPolicy(ctx); !ok {
				return
			}
			resolved = true
		}
		for _, v := range toAppVolumeResources(svc) {
			rt.autoProtectApply(ctx, p, protectPlanItem{Kind: store.BackupResourceKindVolume, AppName: svc.Name, Name: v.Name})
		}
	}
}

func (rt *Router) autoProtectApply(ctx context.Context, p autoProtectPlan, item protectPlanItem) {
	if err := rt.protectOne(ctx, item, p.targetID, p.schedule, p.retain, p.retainDays); err != nil {
		rt.logger.Warn("api: backup auto protect failed", slog.String("kind", item.Kind), slog.String("name", item.Name), slog.String("error", err.Error()))
		return
	}
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	detail, _ := json.Marshal(map[string]any{"kind": item.Kind, "app": item.AppName, "name": item.Name, "target_id": p.targetID, "schedule": p.schedule, "retain": p.retain, "retain_days": p.retainDays})
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: "backup-auto-protect", ActorName: "backup auto protect",
		Ability: AbilityRoot, Method: http.MethodPut, Path: "/api/v1/backups/auto-protect/" + item.Kind + "/" + item.Name, StatusCode: http.StatusOK,
		ClientKind: "system", CreatedAt: store.FormatAuditTime(time.Now()), Action: auditActionBackupAutoProtect, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: backup auto protect audit failed", slog.String("error", err.Error()))
	}
}

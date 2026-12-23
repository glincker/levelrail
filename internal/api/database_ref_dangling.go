package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// detachedAppsHeader lists the visible apps a force delete detached from the database.
const detachedAppsHeader = "X-Detached-Apps"

// detachFailedHeader counts the apps a force delete could not detach, or "unknown".
const detachFailedHeader = "X-Detach-Failed"

// AuditActionDatabaseRefsDetached records one app changed by a force delete.
const AuditActionDatabaseRefsDetached = "database_ref.detached"

const (
	refRemoved  = "removed"
	refDangling = "dangling"
	refFailed   = "failed"
)

type detachedRef struct {
	EnvVar  string `json:"env_var"`
	Field   string `json:"field"`
	Outcome string `json:"outcome"`
}

// databaseInUseMessage names only the apps the caller can see and counts the rest.
func (rt *Router) databaseInUseMessage(w http.ResponseWriter, r *http.Request, users []string) (string, bool) {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: delete database: app visibility", err)
		return "", false
	}
	var parts []string
	hidden := 0
	for _, u := range users {
		if canSee(u) {
			parts = append(parts, u)
		} else {
			hidden++
		}
	}
	if hidden > 0 {
		parts = append(parts, strconv.Itoa(hidden)+" more not visible to you")
	}
	return "database is used by apps (" + strings.Join(parts, ", ") + "); retry with force=true to detach them and delete", true
}

// detachDatabaseRefs removes every app reference to a deleted database, so no app is left
// failing on it and a later database reusing the name is never bound to them.
func (rt *Router) detachDatabaseRefs(ctx context.Context, w http.ResponseWriter, r *http.Request, dbName string) {
	ctx = context.WithoutCancel(ctx)
	users, err := rt.appsUsingDatabase(ctx, dbName)
	if err != nil {
		w.Header().Set(detachFailedHeader, "unknown")
		rt.logger.Error("api: delete database: list apps to detach failed", slog.String("database", dbName), slog.String("error", err.Error()))
		return
	}
	var visible []string
	failed := 0
	canSee, visErr := rt.appVisibilityFilter(r)
	for _, app := range users {
		refs, err := rt.detachAppDatabaseRefs(ctx, app, dbName)
		if len(refs) > 0 {
			rt.auditDatabaseDetach(r, app, dbName, refs, err != nil)
		}
		if err != nil {
			failed++
			rt.logger.Error("api: delete database: detach failed", slog.String("app", app), slog.String("database", dbName), slog.String("error", err.Error()))
			continue
		}
		if visErr == nil && canSee(app) {
			visible = append(visible, app)
		}
	}
	if len(visible) > 0 {
		w.Header().Set(detachedAppsHeader, strings.Join(visible, ","))
	}
	if failed > 0 {
		w.Header().Set(detachFailedHeader, strconv.Itoa(failed))
	}
}

// detachAppDatabaseRefs tries every ref. One that cannot be removed is marked dangling,
// and the error is still returned so the caller reports it.
func (rt *Router) detachAppDatabaseRefs(ctx context.Context, app, dbName string) ([]detachedRef, error) {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil || svc == nil {
		return nil, err
	}
	var refs []detachedRef
	var errs []error
	for envVar, ref := range svc.DatabaseEnv {
		if ref.Database != dbName {
			continue
		}
		outcome := refRemoved
		if err := rt.apps.SetServiceDatabaseEnvVar(ctx, app, envVar, nil); err != nil {
			errs = append(errs, fmt.Errorf("remove %s: %w", envVar, err))
			outcome = refDangling
			ref.Instance = store.DanglingDatabaseInstance
			if err := rt.apps.SetServiceDatabaseEnvVar(ctx, app, envVar, &ref); err != nil {
				errs = append(errs, fmt.Errorf("mark %s dangling: %w", envVar, err))
				outcome = refFailed
			}
		}
		refs = append(refs, detachedRef{EnvVar: envVar, Field: ref.Field, Outcome: outcome})
	}
	if att := svc.DatabaseAttachment; att != nil && att.DatabaseName == dbName {
		outcome := refRemoved
		if err := rt.apps.UpdateServiceDatabaseAttachment(ctx, app, nil); err != nil {
			errs = append(errs, fmt.Errorf("remove attachment: %w", err))
			outcome = refDangling
			dangling := *att
			dangling.InstanceID = store.DanglingDatabaseInstance
			if err := rt.apps.UpdateServiceDatabaseAttachment(ctx, app, &dangling); err != nil {
				errs = append(errs, fmt.Errorf("mark attachment dangling: %w", err))
				outcome = refFailed
			}
		}
		refs = append(refs, detachedRef{EnvVar: att.EnvVar, Field: att.Field, Outcome: outcome})
	}
	return refs, errors.Join(errs...)
}

// auditDatabaseDetach records env var names and fields only, never values.
func (rt *Router) auditDatabaseDetach(r *http.Request, app, dbName string, refs []detachedRef, failed bool) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: database detach audit id failed", slog.String("app", app), slog.String("error", err.Error()))
		return
	}
	status := http.StatusOK
	if failed {
		status = http.StatusInternalServerError
	}
	a := rt.accessActor(r)
	detail, _ := json.Marshal(map[string]any{"app": app, "database": dbName, "refs": refs})
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWriteSensitive, Method: r.Method, Path: r.URL.Path, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     AuditActionDatabaseRefsDetached, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: database detach audit save failed", slog.String("app", app), slog.String("error", err.Error()))
	}
}

package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// autoPromoteAuditScan is how many deploy actions since the previous release are read.
const autoPromoteAuditScan = 500

// autoPromotePeople lists everyone behind the source's current release: the
// enabler, whoever deployed or built it, and those carried from lower steps.
func (rt *Router) autoPromotePeople(ctx context.Context, st autoPromoteStore, s store.AppAutoPromote, ev autoPromoteEval) ([]string, error) {
	// ref: 96c9ecb4421d
	people := map[string]bool{}
	enabler, err := rt.approvalHuman(ctx, s.EnabledByType, s.EnabledByID)
	if err != nil {
		return nil, fmt.Errorf("resolve enabler: %w", err)
	}
	people[enabler] = true
	carried, err := st.ListAutoPromoteReleasePeople(ctx, s.AppName, ev.release)
	if err != nil {
		return nil, err
	}
	for _, id := range carried {
		people[id] = true
	}
	since, err := rt.previousReleaseStart(ctx, s.AppName, ev.image)
	if err != nil {
		return nil, err
	}
	if rt.auditLog == nil {
		return nil, errors.New("no audit log to tell who deployed this release")
	}
	base := store.AuditLikeLiteral("/api/v1/apps/" + s.AppName)
	entries, err := rt.auditLog.ListAuditEntries(ctx, autoPromoteAuditScan, nil, store.AuditEntryFilter{
		Since: since,
		PathLike: []string{
			base, base + "/deploys%", base + "/builds%", base + "/rollback%",
			base + "/bulk-promote-to", base + "/bulk-%deploy%",
		},
	})
	if err != nil {
		return nil, fmt.Errorf("read deploy audit: %w", err)
	}
	for _, e := range entries {
		if e.Method == http.MethodGet || e.StatusCode >= http.StatusBadRequest {
			continue
		}
		human, err := rt.approvalHuman(ctx, e.ActorType, e.ActorID)
		if err != nil {
			return nil, fmt.Errorf("resolve deployer: %w", err)
		}
		people[human] = true
	}
	delete(people, "")
	return slices.Sorted(maps.Keys(people)), nil
}

// previousReleaseStart is when the last deploy of a different image began, so
// audit rows from there on belong to the current release. Zero means no earlier one.
func (rt *Router) previousReleaseStart(ctx context.Context, app, image string) (time.Time, error) {
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return time.Time{}, fmt.Errorf("load deploys: %w", err)
	}
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusSucceeded && docker.UnpinImageRef(a.Image) != docker.UnpinImageRef(image) {
			return a.StartedAt, nil
		}
	}
	return time.Time{}, nil
}

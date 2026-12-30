package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

const builtImagePolicyFix = "This image was built on this server, so it has no registry, registry digest or signature to check. " +
	"Set this rule to warn or off for the app's project or environment, or build the image in CI and deploy it from an allowed registry."

// AdmitDeployPolicy runs the deploy policy for a service a spec file deploy (webhook, git push, build) is
// about to save; previewParent is the app a preview copies, or "". There is no caller to override it, so a violation always refuses.
func (rt *Router) AdmitDeployPolicy(ctx context.Context, svc store.DesiredService, previewParent string) error {
	row, err := rt.apps.GetDesiredService(ctx, svc.Name)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return fmt.Errorf("deploy policy: load app: %w", err)
	}
	isNew := err != nil
	// Putting back what already runs, such as a lost image, must not leave the app down.
	if !isNew && sameReleasePolicySubject(*row, svc) {
		return nil
	}
	candidate := svc
	if candidate.EnvironmentID, err = rt.specPolicyEnvironment(ctx, svc, previewParent); err != nil {
		return fmt.Errorf("deploy policy: %w", err)
	}
	// The saved data decides the backup rules, as on update; a new app or a preview has none to protect.
	candidate.Volumes, candidate.DatabaseAttachment = nil, nil
	if !isNew && previewParent == "" {
		candidate.Volumes, candidate.DatabaseAttachment = row.Volumes, row.DatabaseAttachment
	}
	blocking, err := rt.policyBlocking(ctx, candidate, func(e store.AppEvent) { rt.recordPolicyEvent(ctx, e) })
	if err != nil {
		return fmt.Errorf("deploy policy: load: %w", err)
	}
	if len(blocking) == 0 {
		return nil
	}
	if svc.LocalImageID() != "" {
		for i, v := range blocking {
			if v.Rule != policy.RuleProvenanceCommit && slices.Contains(imagePolicyRules, v.Rule) {
				blocking[i].NextAction = builtImagePolicyFix
			}
		}
	}
	return errors.New("blocked by deploy policy: " + violationText(blocking))
}

// sameReleasePolicySubject reports that next is the release row already runs: the same fixed or locally
// built image, and nothing else a policy rule reads.
func sameReleasePolicySubject(row, next store.DesiredService) bool {
	// A rebuild of the same commit keeps the tag, so the image ID tells whether the content is the same.
	if row.Image != next.Image || row.LocalImageID() != next.LocalImageID() || (docker.ImageDigestOf(row.Image) == "" && row.LocalImageID() == "") {
		return false
	}
	a, b := deployPolicySubject(row), deployPolicySubject(next)
	return max(a.Replicas, 1) == max(b.Replicas, 1) && a.MemoryBytes == b.MemoryBytes && a.NanoCPUs == b.NanoCPUs &&
		a.HasReadiness == b.HasReadiness && sameHardening(a, b) && slices.Equal(a.HostMounts, b.HostMounts) && maps.Equal(a.Labels, b.Labels)
}

func (rt *Router) recordPolicyEvent(ctx context.Context, e store.AppEvent) {
	s := rt.appEvents()
	if s == nil {
		return
	}
	e.Actor = appEventActorSystem
	if err := s.AddAppEvent(ctx, e); err != nil {
		rt.logger.Error("api: record policy event failed", slog.String("error", err.Error()), slog.String("name", e.AppName))
	}
}

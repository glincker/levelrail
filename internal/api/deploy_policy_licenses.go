package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// licenseState reads the package list collected for the image svc is about to run: the SBOM of the
// deploy in progress, else of the newest deploy of the same image. It returns nil when the rule is off.
// A list that was never collected is a warning; one that cannot be read makes the rule fail closed.
func (rt *Router) licenseState(ctx context.Context, set policy.Set, svc store.DesiredService) *policy.LicenseState {
	// ref: 9a1c4e7b2d60
	r, ok := set[policy.RuleRefusedLicenses]
	if !ok || (r.Mode != policy.ModeWarn && r.Mode != policy.ModeEnforce) {
		return nil
	}
	missing := &policy.LicenseState{Missing: true}
	if rt.supplyChain == nil {
		return missing
	}
	unreadable := func(err error) *policy.LicenseState {
		rt.logger.Warn("api: deploy policy: package list", slog.String("name", svc.Name), slog.Any("error", err))
		return &policy.LicenseState{Unreadable: true}
	}
	read := func(attemptID string) (*policy.LicenseState, bool) {
		data, _, err := rt.supplyChain.OpenSBOM(ctx, svc.Name, attemptID)
		if errors.Is(err, supplychain.ErrNotFound) || errors.Is(err, supplychain.ErrNoSBOM) {
			return nil, false
		}
		if err != nil {
			return unreadable(err), true
		}
		_, pkgs, err := supplychain.ParseSBOM(data)
		if err != nil {
			return unreadable(err), true
		}
		st := &policy.LicenseState{}
		for _, p := range pkgs {
			st.Packages = append(st.Packages, policy.LicensedPackage{Name: p.Name, Version: p.Version, License: p.License})
		}
		return st, true
	}
	if id := build.AttemptFrom(ctx); id != "" {
		if st, found := read(id); found {
			return st
		}
	}
	if rt.deployAttempts == nil || svc.Image == "" {
		return missing
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		return unreadable(err)
	}
	digest := docker.ImageDigestOf(svc.Image)
	pinned := digest != ""
	if !pinned {
		digest = svc.LocalImageID()
	}
	for _, a := range attempts {
		sameDigest := digest != "" && strings.HasSuffix(a.ImageDigest, digest)
		// A deploy by tag is recorded with the digest it resolved to.
		ref := a.Image
		if !pinned {
			ref = docker.UnpinImageRef(ref)
		}
		if !sameDigest && (ref != svc.Image || (!pinned && digest != "")) {
			continue
		}
		// A tag can move, so its newest deploy decides which content the older ones must match.
		if digest == "" {
			digest = a.ImageDigest
		}
		if st, found := read(a.ID); found {
			return st
		}
	}
	return missing
}

// errPolicyAnswered stops a deploy whose refusal is already written to the caller.
var errPolicyAnswered = errors.New("deploy policy refusal already answered")

// resolvedPolicyError is a refusal of the content an image deploy resolved to.
type resolvedPolicyError struct{ violations []policy.Violation }

func (e *resolvedPolicyError) Error() string {
	return "blocked by deploy policy: " + violationText(e.violations)
}

func resolvedPolicyRefusal(err error) (string, bool) {
	var refused *resolvedPolicyError
	if !errors.As(err, &refused) {
		return "", false
	}
	return refused.Error(), true
}

// AdmitResolvedImage judges the package list of the content a tag resolved to. The declared image was
// judged before, when its tag could still point at something else.
func (rt *Router) AdmitResolvedImage(ctx context.Context, svc store.DesiredService) error {
	set, err := rt.effectivePolicy(ctx, svc.ProjectID, svc.EnvironmentID)
	if err != nil {
		return fmt.Errorf("deploy policy: load: %w", err)
	}
	set = policy.Set{policy.RuleRefusedLicenses: set[policy.RuleRefusedLicenses]}
	subj := deployPolicySubject(svc)
	if subj.Licenses = rt.licenseState(ctx, set, svc); subj.Licenses == nil {
		return nil
	}
	vs, excepted := rt.splitPolicy(ctx, svc.Name, set, subj)
	if waived := policy.Blocking(excepted); len(waived) > 0 {
		rt.recordPolicyEvent(ctx, exceptionEvent(svc.Name, waived))
	}
	if blocking := policy.Blocking(vs); len(blocking) > 0 {
		return &resolvedPolicyError{violations: blocking}
	}
	return nil
}

// settledPolicy lets the caller behind a deploy answer a refusal with an override.
type settledPolicy struct {
	rt     *Router
	settle func([]policy.Violation) bool
}

func (p settledPolicy) AdmitResolvedImage(ctx context.Context, svc store.DesiredService) error {
	err := p.rt.AdmitResolvedImage(ctx, svc)
	var refused *resolvedPolicyError
	if !errors.As(err, &refused) {
		return err
	}
	if !p.settle(refused.violations) {
		return errPolicyAnswered
	}
	return nil
}

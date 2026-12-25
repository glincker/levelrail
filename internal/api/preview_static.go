package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// previewSiteMarker is what previewAppName puts between the app and the PR
// number; teardown only removes site names that carry it.
const previewSiteMarker = "-pr-"

// isStaticPreviewSource reports whether previews of gs publish files instead of
// starting a container: a single-service source whose build type is static.
func isStaticPreviewSource(gs store.GitSource) bool {
	if len(gs.Services) > 0 {
		return false
	}
	b, err := gs.SpecBuild()
	return err == nil && b.Type == spec.BuildStatic
}

type domainOwnerLookup interface {
	DomainOwnerOf(ctx context.Context, domain string) (owner string, found bool, err error)
}

// preGateStaticPreview writes the basic auth gate before the site exists, so its route is never served ungated.
// A domain owned by someone else is left alone. gated is false when the claim does not exist yet,
// so the caller must gate right after Deploy and before the route is reconciled.
func (rt *Router) preGateStaticPreview(ctx context.Context, appName, previewName, domain string, s store.PreviewAppSettings) (gated bool, err error) {
	if !s.GateBasicAuth || domain == "" {
		return false, nil
	}
	lookup, ok := rt.apps.(domainOwnerLookup)
	if !ok {
		return false, nil
	}
	owner, found, err := lookup.DomainOwnerOf(ctx, domain)
	if err != nil {
		return false, fmt.Errorf("check owner of %q: %w", domain, err)
	}
	// The gate row references the domain claim, which Deploy creates, so only an already owned domain can be gated first.
	if !found || owner != previewName {
		return false, nil
	}
	if err := rt.gatePreviewDomain(ctx, appName, domain, store.PreviewAppSettings{GateUsername: s.GateUsername}); err != nil {
		return false, fmt.Errorf("apply basic auth gate: %w", err)
	}
	return true, nil
}

// inheritSitePassword copies the parent site's password gate onto the preview site
// before Deploy, so no preview host (domain, retry or fallback) is ever served open.
func (rt *Router) inheritSitePassword(ctx context.Context, appName, previewName string) error {
	gs, ok := rt.staticSites.(staticSiteGateStore)
	if !ok {
		return nil
	}
	hash, err := gs.GetStaticSitePasswordHash(ctx, appName)
	if err != nil {
		return fmt.Errorf("read site password of %q: %w", appName, err)
	}
	if hash == "" {
		return nil
	}
	if err := gs.SetStaticSitePasswordHash(ctx, previewName, hash); err != nil {
		return fmt.Errorf("gate preview site %q: %w", previewName, err)
	}
	return nil
}

// deployPreviewStatic publishes the PR's head commit as its own static site
// under previewName, so the live site, its route and its release history are
// never touched. A taken domain retries once without one, like the container
// path.
func (rt *Router) deployPreviewStatic(ctx context.Context, appName, previewName string, gs store.GitSource, sourceDir, headSHA, wantDomain string, policy store.PreviewAppSettings) (usedDomain string, domainConflict bool, err error) {
	prod, err := rt.apps.GetDesiredService(ctx, appName)
	if err != nil {
		return "", false, fmt.Errorf("load production service %q: %w", appName, err)
	}
	gitBuild, err := gs.SpecBuild()
	if err != nil {
		return "", false, fmt.Errorf("resolve build settings for %q: %w", appName, err)
	}
	svcSpec := specServiceFromDesired(*prod, gitBuild)
	svcSpec.Static = gs.StaticOptions()
	// A static build reads build args only, so app env never needs to reach it.
	svcSpec.Port, svcSpec.Env = 0, nil
	svcSpec.Domains = domainSlice(wantDomain)
	req := deploy.Request{ServiceName: previewName, AppID: previewName, Service: svcSpec, Stored: prod, SourceDir: sourceDir, CommitSHA: headSHA, ImageRepo: previewName, Preview: true, PreviewParent: appName, CheckBaseImage: rt.previewImageCheck(previewName), ProjectID: prod.ProjectID}
	ctx = imagesig.WithProjectID(ctx, prod.ProjectID)

	if err := rt.inheritSitePassword(ctx, appName, previewName); err != nil {
		return "", false, err
	}
	preGated, err := rt.preGateStaticPreview(ctx, appName, previewName, wantDomain, policy)
	if err != nil {
		return "", false, err
	}
	_, deployErr := rt.builder.Deploy(ctx, req, build.SlogProgress(rt.logger))
	usedDomain = wantDomain
	var domainTaken *store.ErrDomainTaken
	if deployErr != nil && wantDomain != "" && errors.As(deployErr, &domainTaken) {
		req.Service.Domains = nil
		if _, retryErr := rt.builder.Deploy(ctx, req, build.SlogProgress(rt.logger)); retryErr != nil {
			return "", false, fmt.Errorf("deploy without domain after domain conflict: %w", retryErr)
		}
		usedDomain, domainConflict, deployErr = "", true, nil
	}
	if deployErr != nil {
		return "", false, deployErr
	}
	// A first deploy has no claim to gate before Deploy, so gate before the reconciler can publish the route.
	if policy.GateBasicAuth && usedDomain != "" && !preGated {
		if gateErr := rt.gatePreviewDomain(ctx, appName, usedDomain, store.PreviewAppSettings{GateUsername: policy.GateUsername}); gateErr != nil {
			if rmErr := rt.removeStaticSite(ctx, previewName); rmErr != nil {
				rt.logger.Error("api: remove ungated preview site failed", slog.String("error", rmErr.Error()), slog.String("preview_app_id", previewName))
			}
			return "", false, fmt.Errorf("apply basic auth gate: %w", gateErr)
		}
	}
	rt.nudgeReconciler()
	rt.prunePagesPreviews(ctx, appName, previewName)
	return usedDomain, domainConflict, nil
}

// finishStaticPreviewExposure is finishPreviewExposure for a static preview:
// the DNS record, search hiding and the basic auth gate, without idle sleep
// (there is no container). A requested gate that cannot be applied, or a
// forward-auth gate the static route cannot enforce, is an error so the
// caller does not publish an unprotected preview.
func (rt *Router) finishStaticPreviewExposure(ctx context.Context, appName, previewName, domain string, s store.PreviewAppSettings) ([]string, error) {
	var notes []string
	if domain != "" {
		if res := rt.previewDNS(ctx, previewName, domain); res.DNS == dnsResultError {
			rt.logger.Warn("api: preview dns record failed", slog.String("domain", domain), slog.String("message", res.Message))
			notes = append(notes, "the DNS record could not be created: "+res.Message)
		}
		if g, found, err := rt.domainAuthGate.GetDomainAuthGate(ctx, domain); err != nil {
			return notes, fmt.Errorf("check forward-auth gate for %q: %w", domain, err)
		} else if found && g.Enabled {
			return notes, fmt.Errorf("forward-auth gates are not enforced on static previews, remove the gate on %q", domain)
		}
	}
	gateRequested := s.GateBasicAuth && domain != ""
	s.GateBasicAuth = false
	secNotes, _ := rt.secureReachablePreview(ctx, appName, domain, s)
	notes = append(notes, secNotes...)
	if gateRequested {
		if err := rt.gatePreviewDomain(ctx, appName, domain, store.PreviewAppSettings{GateUsername: s.GateUsername}); err != nil {
			return notes, fmt.Errorf("apply basic auth gate: %w", err)
		}
	}
	return notes, nil
}

// teardownPreviewStatic removes a preview's static site row, route and files.
// It is a no-op for a preview that published none, and never matches a site
// whose name is not a preview name.
func (rt *Router) teardownPreviewStatic(ctx context.Context, previewName string) []string {
	if !strings.Contains(previewName, previewSiteMarker) {
		return nil
	}
	// Domains are read first: the site row (and its domain claims) is gone after removal.
	var domains []string
	if site, err := rt.lookupStaticSite(ctx, previewName); err == nil && site != nil {
		domains = site.Domains
	}
	return rt.removePreviewSite(ctx, previewName, domains)
}

// teardownOwnedPreviewSite removes the site called name only when owner is the preview that
// published it. A branch deploy name says nothing about ownership, so any other site is kept.
func (rt *Router) teardownOwnedPreviewSite(ctx context.Context, name, owner string) []string {
	site, err := rt.lookupStaticSite(ctx, name)
	if err != nil {
		rt.logger.Error("api: teardown preview static site: load failed", slog.String("error", err.Error()), slog.String("site", name))
		return []string{"static:" + name}
	}
	if site == nil {
		return nil
	}
	if site.Owner != owner {
		rt.logger.Warn("api: teardown preview static site: kept a site it does not own", slog.String("site", name), slog.String("preview_app_id", owner))
		return nil
	}
	return rt.removePreviewSite(ctx, name, site.Domains)
}

func (rt *Router) removePreviewSite(ctx context.Context, previewName string, domains []string) []string {
	if err := rt.removeStaticSite(ctx, previewName); err != nil {
		rt.logger.Error("api: teardown preview static site failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewName))
		return []string{"static:" + previewName}
	}
	failed := rt.removePreviewGates(ctx, domains)
	rt.nudgeReconciler()
	return failed
}

// removePreviewGates deletes the basic auth row and stored password of each
// released preview domain so a later owner of the host starts ungated.
func (rt *Router) removePreviewGates(ctx context.Context, domains []string) []string {
	var failed []string
	for _, d := range domains {
		if rt.domainBasicAuth != nil {
			if err := rt.domainBasicAuth.DeleteDomainBasicAuth(ctx, d); err != nil {
				rt.logger.Error("api: teardown preview gate row failed", slog.String("error", err.Error()), slog.String("domain", d))
				failed = append(failed, "gate:"+d)
			}
		}
		if rt.domainBasicAuthSecrets != nil {
			if err := rt.domainBasicAuthSecrets.DeleteAll(ctx, store.DomainBasicAuthSecretsKey(d)); err != nil {
				rt.logger.Error("api: teardown preview gate secret failed", slog.String("error", err.Error()), slog.String("domain", d))
				failed = append(failed, "gate-secret:"+d)
			}
		}
	}
	return failed
}

// staticPreviewNames lists the site names that belong to a live preview or branch deploy row,
// so the orphan sweep never removes a preview that has no service row.
func (rt *Router) staticPreviewNames(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	if rt.branchDeploys != nil {
		branches, err := rt.branchDeploys.ListBranchDeploys(ctx)
		if err != nil {
			return nil, fmt.Errorf("list branch deploys: %w", err)
		}
		for _, b := range branches {
			out[b.DeployAppID] = true
		}
	}
	if rt.previewEnvironments == nil {
		return out, nil
	}
	rows, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		return nil, fmt.Errorf("list preview environments: %w", err)
	}
	for _, p := range rows {
		out[p.PreviewAppID] = true
	}
	return out, nil
}

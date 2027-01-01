package iac

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

const domainWeakenMsg = "domain %s: the change weakens a protection (%s); apply with allow_weaken from a human root session, or change it from the dashboard or the CLI"

const domainNewWeakenMsg = "domain %s: applying now would weaken a protection the plan did not show (%s); plan again, and add a new host to its app first so the plan can read what it still holds"

// pathOf returns the API path of a section, the name its writes carry.
func pathOf(section string) string {
	// ref: d1946cb9b9de
	i := slices.IndexFunc(edgeSections, func(s edgeSection) bool { return s.name == section })
	return edgeSections[i].path
}

// domainAllowed fails the plan for a change the caller may not make, before anything is written.
func (p *planner) domainAllowed(r *Resource, app string, d domainDiff) bool {
	if len(d.rootOnly) > 0 && p.opts.BelowRoot {
		p.failCode(r, CodePermissionDenied, "domain %s changes %s, which needs a root-tier token; nothing was applied", r.Name, strings.Join(d.rootOnly, ", "))
		return false
	}
	if len(d.loosened) > 0 && !p.st.allowWeaken {
		p.fail(r, domainWeakenMsg, r.Name, reasonsOf(d.loosened))
		return false
	}
	return !d.touches(pathOf(sectionRoutes)) || p.routesAllowed(r, app)
}

// routesAllowed keeps path rules inside the domain's own project and on apps the caller may change.
func (p *planner) routesAllowed(r *Resource, app string) bool {
	if addr := blockedRouteAddress(r.Fields); addr != "" {
		p.fail(r, "route target %s is a private, loopback or metadata address, which path rules may not reach", addr)
		return false
	}
	for _, target := range routeApps(r.Fields) {
		if target == app {
			continue
		}
		if p.deniedItem(r, resourceKey(KindApp, "", target)) {
			return false
		}
		if !p.appKnown(target) {
			p.failCode(r, CodeRefAppMissing, "route target app %q does not exist and is not declared in the files", target)
			return false
		}
		if p.appProject(target) != p.appProject(app) {
			p.failCode(r, CodePermissionDenied, routeProjectMsg, target, app)
			return false
		}
		if _, live := p.st.apps[target]; live && p.opts.CanWriteApp != nil && !p.opts.CanWriteApp(target) {
			p.failCode(r, CodePermissionDenied, routeWriteMsg, target)
			return false
		}
	}
	return true
}

// blockedRouteAddress finds a literal address the egress guard refuses. Names
// are resolved and checked again by the control plane on every write.
func blockedRouteAddress(fields map[string]any) string {
	section, _ := fields[sectionRoutes].(map[string]any)
	rules, _ := section["rules"].([]any)
	guard := trafficpolicy.EgressGuardFromEnv(os.Getenv, os.Getenv("APP_PUBLIC_HOST"))
	for _, raw := range rules {
		rule, _ := raw.(map[string]any)
		if rule["action"] != trafficpolicy.ActionURL {
			continue
		}
		u, err := url.Parse(textOf(rule, "url"))
		if err != nil {
			continue
		}
		if addr, err := netip.ParseAddr(u.Hostname()); err == nil && guard.Check(addr) != nil {
			return addr.String()
		}
	}
	return ""
}

const (
	routeProjectMsg = "route target app %q is not in the same project as %q; a path rule can only reach apps of its own project"
	routeWriteMsg   = "you may not change route target app %q, so a path rule cannot send traffic to it"
)

// appProject names the project an app is in after this apply, by id once the project exists.
func (p *planner) appProject(name string) string {
	if doc, ok := p.byKey[resourceKey(KindApp, "", name)]; ok {
		if declared := stringField(doc.Fields, "project"); declared != "" {
			if live, exists := p.st.projects[declared]; exists {
				return live.ID
			}
			return "declared:" + declared
		}
	}
	if live, ok := p.st.apps[name]; ok {
		return live.wire.ProjectID
	}
	return ""
}

// syncDomain attaches a new host and writes its sections. A host this apply attached
// comes off again when one of its declared protections could not be stored.
func (x *executor) syncDomain(ctx context.Context, app string, r *Resource, planned []loosening, attached bool, secret secretLookup) error {
	var added, guarded bool
	var err error
	if !attached {
		added, err = x.addDomain(ctx, app, r.Name)
	}
	if err == nil {
		guarded, err = x.writeSections(ctx, app, r, planned, secret)
	}
	if err == nil || !added || guarded || !declaresProtection(r) {
		return err
	}
	// A cancelled apply must still take the host off.
	if derr := x.removeDomain(context.WithoutCancel(ctx), app, r.Name); derr != nil {
		return fmt.Errorf("%w; domain %s may be served without its protections, remove it from app %s by hand: %w", err, r.Name, app, derr)
	}
	return fmt.Errorf("%w; domain %s was taken off app %s again, because its protections are not all stored", err, r.Name, app)
}

// writeSections compares with live again, since settings can change after the plan and
// a new host may still hold some from an earlier owner.
func (x *executor) writeSections(ctx context.Context, app string, r *Resource, planned []loosening, secret secretLookup) (guarded bool, err error) {
	live, err := readDomain(ctx, x.d, app, r)
	if err != nil {
		return false, err
	}
	d, err := domainSectionChanges(r, live, secret)
	if err != nil {
		return false, err
	}
	if extra := unplanned(d.loosened, planned); len(extra) > 0 {
		return false, fmt.Errorf(domainNewWeakenMsg, r.Name, reasonsOf(extra))
	}
	if d.touches(pathOf(sectionRoutes)) {
		if err := x.checkRouteTargets(ctx, app, r); err != nil {
			return false, err
		}
	}
	return x.writeDomain(ctx, app, r.Name, d.writes)
}

type noAutoDomainKey struct{}

// AutoDomainOff reports whether an app create must not get an automatic domain, because
// its declared host waits for its protections. No HTTP caller can set it.
func AutoDomainOff(ctx context.Context) bool {
	off, _ := ctx.Value(noAutoDomainKey{}).(bool)
	return off
}

// checkRouteTargets repeats the plan's target check on fresh reads, since an app can move or appear in between.
func (x *executor) checkRouteTargets(ctx context.Context, app string, r *Resource) error {
	targets := slices.DeleteFunc(routeApps(r.Fields), func(t string) bool { return t == app })
	if len(targets) == 0 {
		return nil
	}
	if x.opts.CanWriteApp == nil {
		return errors.New("path rules to other apps need a caller whose access can be checked")
	}
	own, err := x.projectOfApp(ctx, app)
	if err != nil {
		return err
	}
	for _, target := range targets {
		if x.appsFailed[target] {
			return fmt.Errorf("route target app %s was not applied", target)
		}
		if !x.opts.CanWriteApp(target) {
			return fmt.Errorf(routeWriteMsg, target)
		}
		project, err := x.projectOfApp(ctx, target)
		if err != nil {
			return err
		}
		if project != own {
			return fmt.Errorf(routeProjectMsg, target, app)
		}
	}
	return nil
}

func (x *executor) projectOfApp(ctx context.Context, name string) (string, error) {
	var w wireApp
	if err := x.do(ctx, http.MethodGet, "/api/v1/apps/"+esc(name), nil, &w); err != nil {
		return "", fmt.Errorf("read app %s: %w", name, err)
	}
	return w.ProjectID, nil
}

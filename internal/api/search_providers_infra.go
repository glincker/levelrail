package api

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/search"
)

const (
	// searchPrefixHostAdmin marks server-wide adopted containers, instance admins only.
	searchPrefixHostAdmin = "hostadmin:"
	// searchPrefixBackupTarget follows the list route's strict isolation rule.
	searchPrefixBackupTarget = "backuptarget:"
	// searchPrefixCertOwners carries a shared certificate's apps, comma separated, in Name.
	searchPrefixCertOwners = "certowners:"
)

func (rt *Router) infraSearchProviders() []search.Provider {
	return append([]search.Provider{
		funcProvider{search.KindExternalApp, rt.externalAppSearchDocs},
		funcProvider{search.KindVolume, rt.volumeSearchDocs},
		funcProvider{search.KindCertificate, rt.certificateSearchDocs},
		funcProvider{search.KindBackupTarget, rt.backupTargetSearchDocs},
		funcProvider{search.KindTailscale, rt.tailscaleSearchDocs},
		funcProvider{search.KindEnvVar, rt.envVarSearchDocs},
		funcProvider{search.KindPipeline, rt.pipelineSearchDocs},
		funcProvider{search.KindMonitor, rt.monitorSearchDocs},
		funcProvider{search.KindAlertRule, rt.alertRuleSearchDocs},
		funcProvider{search.KindIncident, rt.incidentSearchDocs},
	}, rt.connectionSearchProviders()...)
}

func (rt *Router) externalAppSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.externalApps == nil {
		return nil, nil
	}
	apps, err := rt.externalApps.ListExternalApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list external apps: %w", err)
	}
	out := make([]search.Doc, 0, len(apps))
	for _, a := range apps {
		out = append(out, search.Doc{
			Ref: "external-app:" + a.Name, Kind: search.KindExternalApp, Title: a.Name,
			Body:   strings.TrimSpace("external app " + a.ComposeProject + " " + a.ContainerName),
			Prefix: searchPrefixHostAdmin, Name: a.Name, Ability: AbilityRoot, Href: "/external-apps/" + a.Name,
		})
	}
	return out, nil
}

func (rt *Router) volumeSearchDocs(ctx context.Context) ([]search.Doc, error) {
	svcs, err := rt.listPublicApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var out []search.Doc
	for _, s := range svcs {
		for _, v := range s.Volumes {
			// A volume shared inside one compose app is listed once, under its owner.
			if v.Owner != "" && v.Owner != s.Name {
				continue
			}
			out = append(out, search.Doc{
				Ref: "volume:" + s.Name + "/" + v.Name, Kind: search.KindVolume, Title: v.Name, Body: v.ContainerPath, App: s.Name,
				Prefix: resourcePrefixApp, Name: s.Name, Ability: AbilityRead, Href: "/apps/" + s.Name + "/volumes?volume=" + v.Name,
			})
		}
	}
	return out, nil
}

// A certificate is visible only when every app serving its names is: one owner
// is checked as that app, several need root and each app, none is instance wide.
func (rt *Router) certificateSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.certs == nil {
		return nil, nil
	}
	infos, err := alerting.ListCertificates(ctx, rt.certs, alerting.DefaultCertExpiryWarningWindow, time.Now(), rt.logger)
	if err != nil {
		return nil, fmt.Errorf("list certificates: %w", err)
	}
	owners, err := rt.domainOwners(ctx)
	if err != nil {
		return nil, fmt.Errorf("certificate domain owners: %w", err)
	}
	out := make([]search.Doc, 0, len(infos))
	for _, c := range infos {
		apps := map[string]bool{}
		for _, d := range append([]string{c.Domain}, c.SANs...) {
			for _, app := range owners[strings.ToLower(d)] {
				apps[app] = true
			}
		}
		doc := search.Doc{
			Ref: "certificate:" + c.Domain, Kind: search.KindCertificate, Title: c.Domain,
			Body:   strings.TrimSpace("certificate " + strings.Join(c.SANs, " ")),
			Prefix: searchPrefixGlobal, Name: "certificate:" + c.Domain, Ability: AbilityRead, Href: "/domains/certificates",
		}
		names := slices.Sorted(maps.Keys(apps))
		switch {
		case len(names) == 1:
			doc.App, doc.Prefix, doc.Name = names[0], resourcePrefixApp, names[0]
		case len(names) > 1:
			doc.Prefix, doc.Name, doc.Ability = searchPrefixCertOwners, strings.Join(names, ","), AbilityRoot
		}
		out = append(out, doc)
	}
	return out, nil
}

// Name and provider only: endpoints, buckets and keys are never indexed.
func (rt *Router) backupTargetSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.backupTargets == nil {
		return nil, nil
	}
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list backup targets: %w", err)
	}
	out := make([]search.Doc, 0, len(targets))
	for _, t := range targets {
		out = append(out, search.Doc{
			Ref: "backup-target:" + t.ID, Kind: search.KindBackupTarget, Title: t.Name, Body: "backup target " + t.Provider,
			Prefix: searchPrefixBackupTarget, Name: t.ID, Ability: AbilityRead, Href: "/settings/backup-targets",
		})
	}
	return out, nil
}

func (rt *Router) tailscaleSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.tailscale == nil {
		return nil, nil
	}
	serves, err := rt.tailscale.ListTailscaleServes(ctx)
	if err != nil {
		rt.logger.Warn("api: search: list tailscale serves failed", slog.String("error", err.Error()))
		return nil, fmt.Errorf("list tailscale serves: %w", err)
	}
	out := make([]search.Doc, 0, len(serves))
	for _, s := range serves {
		target := s.App
		if target == "" {
			target = tailscaleTargetDashboard
		}
		body := "tailscale serve port " + strconv.Itoa(s.Port)
		if s.Funnel {
			body += " public funnel"
		}
		out = append(out, search.Doc{
			Ref: "tailscale:" + target, Kind: search.KindTailscale, Title: target + " over Tailscale", Body: body, App: s.App,
			Prefix: searchPrefixGlobal, Name: "tailscale:" + target, Ability: AbilityRoot, Href: "/settings/tailscale",
		})
	}
	return out, nil
}

// envVarSearchDocs indexes variable names only. Values are never read into a doc.
func (rt *Router) envVarSearchDocs(ctx context.Context) ([]search.Doc, error) {
	svcs, err := rt.listPublicApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var out []search.Doc
	for _, s := range svcs {
		names := map[string]bool{}
		for k := range s.Env {
			names[k] = true
		}
		for k := range s.DatabaseEnv {
			names[k] = true
		}
		for k := range s.VaultEnv {
			names[k] = true
		}
		for _, ref := range s.SecretEnv {
			names[ref.Name] = true
		}
		for _, k := range slices.Sorted(maps.Keys(names)) {
			out = append(out, search.Doc{
				Ref: "env-var:" + s.Name + "/" + k, Kind: search.KindEnvVar, Title: k, App: s.Name,
				Prefix: resourcePrefixApp, Name: s.Name, Ability: AbilityRead, Href: "/apps/" + s.Name + "/environment",
			})
		}
	}
	return out, nil
}

// volumeAppNames lists the apps that have data to back up.
func (rt *Router) volumeAppNames(ctx context.Context) ([]string, error) {
	svcs, err := rt.listPublicApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var out []string
	for _, s := range svcs {
		if len(s.Volumes) > 0 {
			out = append(out, s.Name)
		}
	}
	return out, nil
}

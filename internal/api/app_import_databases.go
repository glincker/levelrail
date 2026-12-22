package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/appimport"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

const (
	appImportDatabasesManaged = "managed"
	appImportDatabasesSkip    = "skip"
)

type managedDatabases struct {
	refs     []appimport.DBRef
	plan     []platformimport.DatabasePlan
	existing []string
	hosts    map[string]string
	maps     []appimport.Mapping
}

// planManagedDatabases decides which compose database services become managed
// databases. Other platforms hold data, which the database migration hub moves.
func (rt *Router) planManagedDatabases(ctx context.Context, sess store.AppImportSession, live *appImportLive, inv appimport.Inventory) (managedDatabases, error) {
	// ref: 801416a45a13
	out := managedDatabases{hosts: map[string]string{}}
	if live.disc.Platform != platformimport.Compose || rt.databases == nil {
		return out, nil
	}
	mapped := map[string]bool{}
	for _, m := range sess.Mappings {
		mapped[strings.ToLower(m.From)] = true
	}
	linked, err := rt.importLinkedDatabases(ctx, live.disc, inv)
	if err != nil {
		return out, err
	}
	refByID := map[string]appimport.DBRef{}
	for _, r := range inv.Databases {
		// A database an earlier stage of this import created is still ours to link.
		if linked[r.Target] {
			r.Target, r.TargetHost = "", ""
		}
		if appimport.ManagedEngine(r.Engine) && r.Target == "" && !mapped[strings.ToLower(r.Host)] {
			r.Managed, r.Create = true, !live.skipAllDBs && !live.skipDBs[r.SourceID]
			refByID[r.SourceID] = r
		}
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return out, fmt.Errorf("list databases: %w", err)
	}
	opts := platformimport.PlanOptions{Collision: sess.Collision, ExistingDatabases: map[string]string{}}
	allow := importDBAllowFrom(ctx)
	for _, d := range dbs {
		// A hidden database must plan like a missing one, or its name leaks.
		if !allow(d.Name) {
			continue
		}
		opts.ExistingDatabases[d.Name] = d.Engine + ":" + d.Version
	}
	disc := &platformimport.Discovery{Platform: live.disc.Platform, Projects: live.disc.Projects}
	for _, d := range live.disc.Databases {
		if refByID[d.SourceID].Create {
			disc.Databases = append(disc.Databases, d)
		}
	}
	plan := platformimport.BuildPlan(disc, opts)
	out.plan = plan.Databases
	targets := map[string]string{}
	for _, it := range plan.Report.Items {
		if it.Kind != "database" {
			continue
		}
		targets[it.SourceID] = it.Target
		if it.Status == platformimport.StatusAlready {
			out.existing = append(out.existing, it.Target)
		}
	}
	for id, r := range refByID {
		if r.Create {
			r.NewName = targets[id]
			r.Create = r.NewName != ""
		}
		if r.Create {
			out.hosts[r.Host] = r.NewName
			out.maps = append(out.maps, appimport.Mapping{From: r.Host, To: application.DatabaseHost(r.NewName, rt.meshZone)})
		}
		out.refs = append(out.refs, r)
	}
	return out, nil
}

// importLinkedDatabases returns the databases here that an app imported from
// this platform already uses, by link or by hostname.
func (rt *Router) importLinkedDatabases(ctx context.Context, disc *platformimport.Discovery, inv appimport.Inventory) (map[string]bool, error) {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	out := map[string]bool{}
	for _, s := range svcs {
		if !strings.HasPrefix(s.Labels[platformimport.LabelSourceID], string(disc.Platform)+":") {
			continue
		}
		for _, r := range inv.Databases {
			if r.Target == "" {
				continue
			}
			hosts := []string{application.DatabaseHost(r.Target, rt.meshZone)}
			if rt.meshDatabaseZone != "" {
				hosts = append(hosts, application.DatabaseHost(r.Target, rt.meshDatabaseZone))
			}
			for _, ref := range s.DatabaseEnv {
				out[r.Target] = out[r.Target] || ref.Database == r.Target
			}
			for _, v := range s.Env {
				for _, host := range hosts {
					out[r.Target] = out[r.Target] || (host != "" && appimport.ReferencesHost(v, host))
				}
			}
		}
	}
	return out, nil
}

// composeInventory is the inventory as stored on items, so an app whose only
// issue is a database we create is selected by default.
func (rt *Router) composeInventory(ctx context.Context, sess store.AppImportSession, disc *platformimport.Discovery, ictx appimport.Context, live *appImportLive) (appimport.Inventory, error) {
	inv := appimport.BuildInventory(disc, ictx)
	if live == nil {
		live = &appImportLive{disc: disc}
	}
	managed, err := rt.planManagedDatabases(ctx, sess, live, inv)
	if err != nil {
		return inv, err
	}
	appimport.ApplyManaged(&inv, managed.refs)
	return inv, nil
}

// chooseDatabases applies the request's choice; without one the earlier choice stays.
func (s *appImportState) chooseDatabases(id, choice string) {
	cur := s.get(id)
	switch {
	case cur == nil:
	case choice == appImportDatabasesSkip:
		s.setSkippedDatabases(id, true, nil)
	case choice == appImportDatabasesManaged && cur.skipAllDBs:
		s.setSkippedDatabases(id, false, nil)
	}
}

// setSkippedDatabases records the choice next to the in-memory source.
func (s *appImportState) setSkippedDatabases(id string, all bool, ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.live[id]
	if !ok {
		return
	}
	next := *old
	next.skipAllDBs, next.skipDBs = all, map[string]bool{}
	for _, v := range ids {
		next.skipDBs[v] = true
	}
	s.live[id] = &next
}

// createImportDatabases creates the planned databases and returns the failures by name.
func (a *importApplier) createImportDatabases(ctx context.Context, plan []platformimport.DatabasePlan) map[string]error {
	failed := map[string]error{}
	for _, d := range plan {
		if _, err := a.CreateDatabase(ctx, d); err != nil {
			failed[d.Name] = err
		}
	}
	return failed
}

func failedLink(links []appimport.EnvLink, failed map[string]error) error {
	for _, l := range links {
		if err := failed[l.Database]; err != nil {
			return fmt.Errorf("managed database %q could not be created: %w", l.Database, err)
		}
	}
	return nil
}

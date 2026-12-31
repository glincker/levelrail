package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbauthz"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	drillKindApp      = "app"
	drillKindDatabase = "database"
	drillKindVolume   = "volume"

	drillMethodRehearsal = "rehearsal"
	drillMethodBackup    = "backup_drill"

	drillNoBackup          = "no_backup"
	drillTargetLocal       = "backup_target_not_drillable"
	drillNoHealthCheck     = "no_health_check"
	drillExternal          = "external_database"
	drillOtherServer       = "other_server"
	drillNoAccess          = "no_access"
	drillEngineUnsupported = "engine_unsupported"
	drillNothing           = "nothing_to_restore"
	drillUnavailable       = "rehearsal_unavailable"
)

type projectDrillStore interface {
	CreateProjectDrill(ctx context.Context, d store.ProjectDrill, keep int) error
	UpdateProjectDrillItem(ctx context.Context, drillID string, it store.ProjectDrillItem) error
	FinishProjectDrill(ctx context.Context, id, status, reason, at string) error
	InterruptProjectDrills(ctx context.Context, at string) error
	ListProjectDrills(ctx context.Context, projectID string, limit int) ([]store.ProjectDrill, error)
	GetProjectDrill(ctx context.Context, projectID, id string) (store.ProjectDrill, error)
	RunningProjectDrill(ctx context.Context) (store.ProjectDrill, bool, error)
	SetProjectDrillSchedule(ctx context.Context, s store.ProjectDrillSchedule) error
	ListProjectDrillSchedules(ctx context.Context) ([]store.ProjectDrillSchedule, error)
	UpdateProjectDrillSchedule(ctx context.Context, s store.ProjectDrillSchedule, readAt string) error
	ListSucceededVolumeBackups(ctx context.Context, serviceName, volumeName string) ([]store.BackupHistory, error)
	ListBackupHistory(ctx context.Context, databaseName string, limit int, before *time.Time) ([]store.BackupHistory, error)
}

// plannedDrillItem is one app, database or volume before anything runs; Reason says why it cannot be proven.
type plannedDrillItem struct {
	Kind, Name, Method, Reason string
	App, Volume, Database      string
	Backup                     *store.BackupHistory
	ExpectedMS                 *int64
}

func (p plannedDrillItem) provable() bool { return p.Method != "" && p.Reason == "" }

func (p plannedDrillItem) backupAt() string {
	// ref: 98e743e334e7
	if p.Backup == nil {
		return ""
	}
	return p.Backup.StartedAt
}

// planProjectDrill lists what a drill of the project covers. It makes no access check.
func (rt *Router) planProjectDrill(ctx context.Context, ds projectDrillStore, projectID string) ([]plannedDrillItem, error) {
	apps, err := rt.apps.ListDesiredServicesByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	dbs, err := rt.databases.ListDesiredDatabasesByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(apps, func(a, b store.DesiredService) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(dbs, func(a, b store.DesiredDatabase) int { return strings.Compare(a.Name, b.Name) })

	newest := map[string]*store.BackupHistory{}
	for _, d := range dbs {
		h, err := newestDrillBackup(ctx, ds, d)
		if err != nil {
			return nil, err
		}
		newest[d.Name] = h
	}
	covered := map[string]bool{}
	var out []plannedDrillItem
	for i := range apps {
		it, err := rt.planDrillApp(ctx, &apps[i], projectID, newest)
		if err != nil {
			return nil, err
		}
		if it.provable() {
			covered[it.Database] = true
		}
		out = append(out, it)
	}
	for _, d := range dbs {
		if covered[d.Name] {
			continue
		}
		it := plannedDrillItem{Kind: drillKindDatabase, Name: d.Name, Database: d.Name, Backup: newest[d.Name]}
		if err := rt.planBackupDrill(ctx, &it); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	for _, a := range apps {
		for _, v := range a.Volumes {
			// Backups and the trigger command know a volume by its logical name, not the Docker one.
			vol, owned := ownedVolume(a, v)
			if !owned {
				continue
			}
			rows, err := ds.ListSucceededVolumeBackups(ctx, a.Name, vol)
			if err != nil {
				return nil, err
			}
			it := plannedDrillItem{Kind: drillKindVolume, Name: a.Name + "/" + vol, App: a.Name, Volume: vol}
			if len(rows) > 0 {
				it.Backup = &rows[0]
			}
			if err := rt.planBackupDrill(ctx, &it); err != nil {
				return nil, err
			}
			out = append(out, it)
		}
	}
	return out, nil
}

// newestDrillBackup is the newest backup a drill may restore: the same rows a rehearsal accepts.
func newestDrillBackup(ctx context.Context, ds projectDrillStore, d store.DesiredDatabase) (*store.BackupHistory, error) {
	rows, err := ds.ListBackupHistory(ctx, d.Name, rehearsalBackupScan, nil)
	if err != nil {
		return nil, err
	}
	for _, h := range rows {
		if h.Status != store.BackupStatusSucceeded || store.IsContinuousCopy(h.ObjectKey) ||
			h.ResourceKind == store.BackupResourceKindVolume || h.DatabaseName != d.Name {
			continue
		}
		if !d.OwnsBackup(h.InstanceID, h.StartedAt) {
			return nil, nil
		}
		return &h, nil
	}
	return nil, nil
}

func (rt *Router) planBackupDrill(ctx context.Context, it *plannedDrillItem) error {
	if it.Backup == nil {
		it.Reason = drillNoBackup
		return nil
	}
	t, err := rt.backupTargets.GetBackupTarget(ctx, it.Backup.TargetID)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		it.Reason = drillTargetLocal
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case strings.HasPrefix(t.Endpoint, store.LocalEndpointScheme) || strings.HasPrefix(t.Endpoint, backup.AgentEndpointScheme):
		it.Reason = drillTargetLocal
	case rt.backupProtection == nil || rt.backupProtectionStore == nil:
		it.Reason = drillUnavailable
	default:
		it.Method = drillMethodBackup
	}
	return nil
}

// planDrillApp picks the linked PostgreSQL database an app can be booted against.
func (rt *Router) planDrillApp(ctx context.Context, svc *store.DesiredService, projectID string, newest map[string]*store.BackupHistory) (plannedDrillItem, error) {
	it := plannedDrillItem{Kind: drillKindApp, Name: svc.Name, App: svc.Name, Reason: drillNothing}
	var linked []string
	for _, ref := range databaseEnvRefs(svc) {
		linked = append(linked, ref.Database)
	}
	slices.Sort(linked)
	for _, name := range slices.Compact(linked) {
		d, external, err := rt.lookupAppDatabase(ctx, name)
		if errors.Is(err, store.ErrDatabaseNotFound) {
			continue
		}
		if err != nil {
			return it, err
		}
		switch {
		case external:
			it.Reason = drillExternal
		case d.Engine != store.EnginePostgres:
			it.Reason = drillEngineUnsupported
		case d.ProjectID != projectID:
			it.Reason = drillUnavailable
		case newest[name] == nil:
			it.Reason, it.Database = drillNoBackup, name
		default:
			it.Reason, it.Database, it.Backup = "", name, newest[name]
		}
		if it.Reason == "" {
			break
		}
	}
	if it.Reason != "" {
		return it, nil
	}
	_, k8s := rt.appK8sTargetOf(ctx, svc.Name)
	_, healthy := bootHealthCheck(svc)
	switch {
	case !rt.isLocalNode(svc.NodeID):
		it.Reason = drillOtherServer
	case !healthy:
		it.Reason = drillNoHealthCheck
	case k8s || !svc.ExecEnabled || svc.Image == "" || appspec.IsPendingImage(svc.Image):
		it.Reason = drillUnavailable
	default:
		if _, ok := rt.drillRehearsalTools(ctx); !ok {
			it.Reason = drillUnavailable
		} else {
			it.Method = drillMethodRehearsal
		}
	}
	return it, nil
}

// drillRehearsalTools resolves what a boot rehearsal needs on this server.
func (rt *Router) drillRehearsalTools(ctx context.Context) (bootLaunch, bool) {
	var l bootLaunch
	rs, ok1 := rt.databases.(migrationRehearsalStore)
	builder, ok2 := rt.scheduledTaskRunner.(debugCopyBuilder)
	restorer, ok3 := rt.backupProtection.(rehearsalRestorer)
	if !ok1 || !ok2 || !ok3 || rt.execRuntime == nil {
		return l, false
	}
	runtime, err := rt.execRuntime("")
	if err != nil {
		return l, false
	}
	isolator, ok := runtime.(rehearsalIsolator)
	if !ok || isolator.CheckHostIsolation(ctx) != nil {
		return l, false
	}
	l.store, l.builder, l.runtime, l.isolator, l.restorer = rs, builder, runtime, isolator, restorer
	return l, true
}

// drillNeed is one ability an item needs on one resource; a database need with admin also asks database access.
type drillNeed struct {
	ability string
	ref     resourceRef
	dbAdmin string
}

// drillItemNeeds is what the item's own endpoint would ask of a caller.
func drillItemNeeds(it plannedDrillItem) []drillNeed {
	switch {
	case it.Method == drillMethodRehearsal:
		return []drillNeed{
			{ability: AbilityRoot, ref: appRef(it.App)},
			{ability: AbilityRoot, ref: databaseRef(it.Database), dbAdmin: it.Database},
			{ability: AbilityWriteSensitive, ref: databaseRef(it.Database)},
		}
	case it.Kind == drillKindDatabase:
		return []drillNeed{{ability: AbilityWriteSensitive, ref: databaseRef(it.Database)}}
	}
	return []drillNeed{{ability: AbilityWriteSensitive, ref: appRef(it.App)}}
}

// drillAllowed answers whether one principal may run one item.
type drillAllowed func(ctx context.Context, it plannedDrillItem) (bool, error)

// principalDrillAccess checks a schedule's creator as they are now.
func (rt *Router) principalDrillAccess(ctx context.Context, principalType, principalID string) (sleepActor, drillAllowed, error) {
	actor, err := rt.scheduleActor(ctx, principalType, principalID)
	if err != nil {
		return actor, nil, err
	}
	abilities, err := rt.scheduleCreatorAbilities(ctx, principalType, principalID)
	if err != nil {
		return actor, nil, err
	}
	caller := dbauthz.Caller{PrincipalType: principalType, PrincipalID: principalID, Abilities: abilities}
	return actor, func(ctx context.Context, it plannedDrillItem) (bool, error) {
		for _, n := range drillItemNeeds(it) {
			ok, err := actor.allowed(ctx, n.ability, n.ref)
			if err != nil || !ok {
				return false, err
			}
			if n.dbAdmin != "" {
				allowed, hidden, err := resolveImplied(ctx, &dbauthz.Resolver{Engine: &dbPolicyEngine{rt: rt}}, caller, dbauthz.ResourcePrefix+n.dbAdmin, dbauthz.ActionAdmin)
				if err != nil || !allowed || hidden {
					return false, err
				}
			}
		}
		return true, nil
	}, nil
}

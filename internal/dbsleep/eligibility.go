// Package dbsleep puts a managed database to sleep and wakes it.
package dbsleep

import (
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// Blocker codes, stable for API and CLI callers.
const (
	CodeStopped        = "database_stopped"
	CodeLinkedApps     = "linked_apps_running"
	CodeRestoreRunning = "restore_running"
	CodeImportRunning  = "import_or_restore_running"
	CodeUpgradeRunning = "upgrade_running"
	CodeBackupRunning  = "backup_running"
	CodeProtected      = "protected_environment"
	CodeUnverifiedApps = "linked_apps_unverified"
	CodePoolerEnabled  = "pooler_enabled"
	CodeDependentBusy  = "dependent_database_busy"
)

// Blocker is one reason a database cannot sleep now.
type Blocker struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// Facts is everything eligibility is decided from.
type Facts struct {
	// Stopped means stopped by hand, not asleep.
	Stopped    bool
	LinkedApps []string
	// UnverifiedApps are running apps with env values that cannot be shown not to name the database.
	UnverifiedApps []string
	// HiddenLinked and HiddenUnverified count apps of those two kinds the caller may not see.
	HiddenLinked     int
	HiddenUnverified int
	PoolerEnabled    bool
	// DependentsBusy counts databases still being built from this one.
	DependentsBusy int
	Restoring      bool
	Importing      bool
	Upgrading      bool
	BackingUp      bool
	// ProtectedEnv is the name of the protected environment the database is in.
	ProtectedEnv string
}

// Evaluate returns the blockers for f, empty when the database may sleep.
func Evaluate(f Facts) []Blocker {
	// ref: 757e35e41418
	out := []Blocker{}
	add := func(on bool, code, detail string) {
		if on {
			out = append(out, Blocker{Code: code, Detail: detail})
		}
	}
	add(f.Stopped, CodeStopped, "the database is stopped, there is nothing to put to sleep")
	add(len(f.LinkedApps)+f.HiddenLinked > 0, CodeLinkedApps, "running apps use this database: "+appList(f.LinkedApps, f.HiddenLinked)+". Stop or sleep them first")
	add(len(f.UnverifiedApps)+f.HiddenUnverified > 0, CodeUnverifiedApps, "running apps have env values that cannot be checked for a link to this database: "+appList(f.UnverifiedApps, f.HiddenUnverified)+". Stop or sleep them first")
	add(f.PoolerEnabled, CodePoolerEnabled, "the connection pooler is enabled, disable it first")
	add(f.DependentsBusy > 0, CodeDependentBusy, "a branch of this database is still being created, reset or promoted")
	add(f.ProtectedEnv != "", CodeProtected, "the database is in protected environment "+f.ProtectedEnv+", it cannot be put to sleep")
	add(f.Restoring, CodeRestoreRunning, "a restore is running")
	add(f.Importing, CodeImportRunning, "an import or restore is running")
	add(f.Upgrading, CodeUpgradeRunning, "a version upgrade is running")
	add(f.BackingUp, CodeBackupRunning, "a backup is running")
	return out
}

// appList names the apps the caller may see and only counts the rest.
func appList(names []string, hidden int) string {
	if hidden == 0 {
		return strings.Join(names, ", ")
	}
	rest := strconv.Itoa(hidden) + " you cannot view"
	if len(names) == 0 {
		return rest
	}
	return strings.Join(names, ", ") + " and " + rest
}

// databaseHosts are the names an env value can use to reach the database or its pooler.
func databaseHosts(name, meshZone string) []string {
	hosts := []string{database.ContainerName(name), database.PoolerContainerName(name)}
	if meshZone != "" {
		hosts = append(hosts, name+"."+meshZone)
	}
	return hosts
}

func linksTo(svc store.DesiredService, name string, hosts []string) bool {
	if svc.DatabaseAttachment != nil && svc.DatabaseAttachment.DatabaseName == name {
		return true
	}
	for _, ref := range svc.DatabaseEnv {
		if ref.Database == name {
			return true
		}
	}
	for _, v := range svc.Env {
		if namesAnyHost(v, hosts) {
			return true
		}
	}
	return false
}

func namesAnyHost(value string, hosts []string) bool {
	lower := strings.ToLower(value)
	return slices.ContainsFunc(hosts, func(h string) bool { return namesHost(lower, strings.ToLower(h)) })
}

// namesHost matches host as a whole name, so db-shop does not match db-shop2.
func namesHost(value, host string) bool {
	isName := func(b byte) bool {
		return b == '-' || b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
	}
	for i := 0; ; {
		j := strings.Index(value[i:], host)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(host)
		if (start == 0 || !isName(value[start-1])) && (end == len(value) || !isName(value[end])) {
			return true
		}
		i = start + 1
	}
}

// Package dbsleep puts a managed database to sleep and wakes it.
package dbsleep

import (
	"sort"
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
	Restoring  bool
	Importing  bool
	Upgrading  bool
	BackingUp  bool
	// ProtectedEnv is the name of the protected environment the database is in.
	ProtectedEnv string
}

// Evaluate returns the blockers for f, empty when the database may sleep.
func Evaluate(f Facts) []Blocker {
	out := []Blocker{}
	add := func(on bool, code, detail string) {
		if on {
			out = append(out, Blocker{Code: code, Detail: detail})
		}
	}
	add(f.Stopped, CodeStopped, "the database is stopped, there is nothing to put to sleep")
	add(len(f.LinkedApps) > 0, CodeLinkedApps, "running apps use this database: "+strings.Join(f.LinkedApps, ", ")+". Stop or sleep them first")
	add(f.ProtectedEnv != "", CodeProtected, "the database is in protected environment "+f.ProtectedEnv+", it cannot be put to sleep")
	add(f.Restoring, CodeRestoreRunning, "a restore is running")
	add(f.Importing, CodeImportRunning, "an import or restore is running")
	add(f.Upgrading, CodeUpgradeRunning, "a version upgrade is running")
	add(f.BackingUp, CodeBackupRunning, "a backup is running")
	return out
}

// RunningLinkedApps returns the apps that are not stopped and reference the database by
// attachment, env reference or a plain env value naming its container.
func RunningLinkedApps(name string, svcs []store.DesiredService) []string {
	host := database.ContainerName(name)
	var out []string
	for _, svc := range svcs {
		if !svc.Suspended && linksTo(svc, name, host) {
			out = append(out, svc.Name)
		}
	}
	sort.Strings(out)
	return out
}

func linksTo(svc store.DesiredService, name, host string) bool {
	if svc.DatabaseAttachment != nil && svc.DatabaseAttachment.DatabaseName == name {
		return true
	}
	for _, ref := range svc.DatabaseEnv {
		if ref.Database == name {
			return true
		}
	}
	for _, v := range svc.Env {
		if namesHost(v, host) {
			return true
		}
	}
	return false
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

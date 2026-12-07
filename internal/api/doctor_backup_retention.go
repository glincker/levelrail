package api

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// doctorCheckBackupRetention warns for scheduled database backups that keep every
// copy: no count or age rule of their own and a default retention of 0.
func (rt *Router) doctorCheckBackupRetention(ctx context.Context) doctorCheckResource {
	// ref: 8e38547b3a3e
	const code, name = "backup_retention", "Backup retention"
	if rt.databases == nil || rt.runtimeSettings == nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "backup schedules are not available"}
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "could not list databases"}
	}
	if rt.runtimeSettings.Int(ctx, runtimesettings.KeyBackupDefaultRetentionHours) > 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "scheduled backups fall back to the default retention window"}
	}
	var open []string
	for _, d := range dbs {
		if d.BackupSchedule != "" && d.BackupRetain == 0 && d.BackupRetainDays == 0 {
			open = append(open, d.Name)
		}
	}
	if len(open) == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "every scheduled backup has a retention rule"}
	}
	sort.Strings(open)
	return doctorCheckResource{
		Code: code, Name: name, Status: doctorStatusWarn,
		Message: fmt.Sprintf("%d scheduled databases keep every backup forever (%s)", len(open), strings.Join(open, ", ")),
		Fix:     "Set backup.default_retention_hours in runtime settings (for example 168) or a retention rule on each database. This only affects future prunes and never deletes anything now; preview a volume rule with the retention preview first.",
	}
}

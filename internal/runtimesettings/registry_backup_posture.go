package runtimesettings

import (
	"fmt"
	"strconv"
	"strings"
)

// Keys for the recovery posture targets and the unprotected resource alert.
const (
	KeyBackupTargetRPOHours             = "backups.target_rpo_hours"
	KeyBackupTargetRTOMinutes           = "backups.target_rto_minutes"
	KeyBackupResourceTargets            = "backups.resource_targets"
	KeyBackupUnprotectedIncludeNeverRan = "backups.unprotected_alert_include_never_ran"
)

func init() {
	Register(Definition{
		Key: KeyBackupTargetRPOHours, Category: CategoryRetention, Kind: KindInt, Default: "0",
		Env: "APP_BACKUP_TARGET_RPO_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 8760),
		Title:       "Recovery point target (hours)",
		Description: "The most data you accept to lose. The recovery posture card turns red for a resource whose newest backup is older than this. 0 sets no target.",
	})
	Register(Definition{
		Key: KeyBackupTargetRTOMinutes, Category: CategoryRetention, Kind: KindInt, Default: "0",
		Env: "APP_BACKUP_TARGET_RTO_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(0, 10080),
		Title:       "Recovery time target (minutes)",
		Description: "The longest restore you accept. The recovery posture card turns red for a resource whose last restore drill took longer than this. 0 sets no target.",
	})
	Register(Definition{
		Key: KeyBackupResourceTargets, Category: CategoryRetention, Kind: KindString, Default: "",
		Env: "APP_BACKUP_RESOURCE_TARGETS", Apply: ApplyLive,
		CheckValue:  func(v string) error { _, err := ParseResourceTargets(v); return err },
		Title:       "Recovery targets per resource",
		Description: "Overrides of the two targets above, comma separated, each as database/name=rpoHours:rtoMinutes or volume/app/name=rpoHours:rtoMinutes. Leave a part empty to keep the fleet target, for example database/orders=1: sets only the recovery point.",
	})
	Register(Definition{
		Key: KeyBackupUnprotectedIncludeNeverRan, Category: CategoryRetention, Kind: KindBool, Default: "true",
		Env: "APP_BACKUP_UNPROTECTED_INCLUDE_NEVER_RAN", Apply: ApplyLive,
		Title:       "Unprotected resource alert: include scheduled but never run",
		Description: "The backup_unprotected alert always counts resources with no backup schedule. When on, it also counts resources that are scheduled but whose first backup never completed. The rule's own wait time is the grace period.",
	})
}

// ResourceTarget is one per resource override. Zero keeps the fleet target.
type ResourceTarget struct {
	RPOHours   int
	RTOMinutes int
}

// ParseResourceTargets reads the per resource list: entries split by comma or newline, each
// "kind/name=rpoHours:rtoMinutes" with kind database or volume.
func ParseResourceTargets(raw string) (map[string]ResourceTarget, error) {
	out := map[string]ResourceTarget{}
	for _, entry := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' }) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		key, val, ok := strings.Cut(entry, "=")
		key = strings.TrimSpace(key)
		if !ok || !strings.HasPrefix(key, "database/") && !strings.HasPrefix(key, "volume/") {
			return nil, fmt.Errorf("entry %q must look like database/name=rpoHours:rtoMinutes", entry)
		}
		rpo, rto, _ := strings.Cut(val, ":")
		var t ResourceTarget
		for _, f := range []struct {
			text string
			dst  *int
			what string
		}{{rpo, &t.RPOHours, "rpo hours"}, {rto, &t.RTOMinutes, "rto minutes"}} {
			if f.text = strings.TrimSpace(f.text); f.text == "" {
				continue
			}
			n, err := strconv.Atoi(f.text)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("entry %q: %s must be a non-negative number", entry, f.what)
			}
			*f.dst = n
		}
		out[key] = t
	}
	return out, nil
}

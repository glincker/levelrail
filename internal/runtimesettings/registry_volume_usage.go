package runtimesettings

import (
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/spendcap"
)

// Registered keys for volume usage alerts and the volume size history.
const (
	KeyVolumesUsageAlertPercent    = "volumes.usage_alert_percent"
	KeyVolumesSizeHistoryRetention = "volumes.size_history_retention"
	minVolumeHistoryRetention      = time.Hour
	maxVolumeHistoryRetention      = 365 * 24 * time.Hour

	KeyVolumesSizeBudgets          = "volumes.size_budgets"
	KeyVolumesForecastWarnDays     = "volumes.forecast_warn_days"
	KeyVolumesGrowthAlertPerDay    = "volumes.growth_alert_per_day"
	KeyVolumesBackupStaleIntervals = "volumes.backup_stale_intervals"
)

// ParseVolumeBudgets reads "app/volume=10GiB, app/other=500MiB" into bytes per volume.
func ParseVolumeBudgets(v string) (map[string]int64, error) {
	out := map[string]int64{}
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		name, size, found := strings.Cut(item, "=")
		app, vol, slash := strings.Cut(strings.TrimSpace(name), "/")
		if !found || !slash || app == "" || vol == "" {
			return nil, fmt.Errorf("invalid budget %q, want app/volume=10GiB", item)
		}
		n, err := spendcap.ParseBytes(size)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("invalid budget size in %q, want a size such as 10GiB", item)
		}
		out[app+"/"+vol] = n
	}
	return out, nil
}

func init() {
	registerLimit(Definition{
		Key: KeyVolumesUsageAlertPercent, Category: CategoryObservability, Default: "90", Env: "APP_VOLUMES_USAGE_ALERT_PERCENT", Apply: ApplyLive,
		Title:       "Volume usage alert threshold",
		Description: "Percent at which a volume usage rule fires, from 1 to 100: of the volume's size budget when it has one, else of the filesystem holding it. A change applies to the next evaluation.",
	}, 1, 100)
	Register(Definition{
		Key: KeyVolumesSizeHistoryRetention, Category: CategoryObservability, Kind: KindDuration, Default: "168h",
		Env: "APP_VOLUMES_SIZE_HISTORY_RETENTION", Apply: ApplyLive, CheckValue: durationRangeCheck(minVolumeHistoryRetention, maxVolumeHistoryRetention),
		Title:       "Volume size history retention",
		Description: "How long volume size samples are kept for the size history, from 1h to 8760h. A change applies to the next prune.",
	})
	Register(Definition{
		Key: KeyVolumesSizeBudgets, Category: CategoryObservability, Kind: KindString, Default: "",
		Env: "APP_VOLUMES_SIZE_BUDGETS", Apply: ApplyLive,
		CheckValue:  func(v string) error { _, err := ParseVolumeBudgets(v); return err },
		Title:       "Volume size budgets",
		Description: "Optional size budget per volume as comma separated app/volume=10GiB entries. Usage percent and the full forecast are then measured against the budget instead of the filesystem.",
	})
	registerLimit(Definition{
		Key: KeyVolumesForecastWarnDays, Category: CategoryObservability, Default: "14", Env: "APP_VOLUMES_FORECAST_WARN_DAYS", Apply: ApplyLive,
		Title:       "Volume full warning, days left",
		Description: "A volume usage rule fires when the last 7 days of growth say the volume fills its budget or filesystem within this many days. 0 turns the forecast off.",
	}, 0, 365)
	Register(Definition{
		Key: KeyVolumesGrowthAlertPerDay, Category: CategoryObservability, Kind: KindString, Default: "",
		Env: "APP_VOLUMES_GROWTH_ALERT_PER_DAY", Apply: ApplyLive,
		CheckValue: func(v string) error {
			if strings.TrimSpace(v) == "" {
				return nil
			}
			_, err := spendcap.ParseBytes(v)
			return err
		},
		Title:       "Volume growth rate alert",
		Description: "A volume usage rule fires when a volume grows by at least this much per day, such as 5GiB. Empty turns it off.",
	})
	registerLimit(Definition{
		Key: KeyVolumesBackupStaleIntervals, Category: CategoryObservability, Default: "2", Env: "APP_VOLUMES_BACKUP_STALE_INTERVALS", Apply: ApplyLive,
		Title:       "Volume backup stale after intervals",
		Description: "A volume usage rule fires when a scheduled volume backup is older than this many of its own intervals. 0 turns it off.",
	}, 0, 30)
}

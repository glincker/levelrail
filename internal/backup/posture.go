package backup

import (
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Posture states of one resource against its recovery targets.
const (
	PostureOK          = "ok"
	PostureOverTarget  = "over_target"
	PostureNoData      = "no_data"
	PostureUnprotected = "unprotected"
)

// PostureTarget is an optional recovery point and time target. Zero means unset.
type PostureTarget struct {
	RPO time.Duration
	RTO time.Duration
}

// PostureTargets holds the fleet wide targets and per resource overrides keyed by PostureKey.
type PostureTargets struct {
	Default     PostureTarget
	PerResource map[string]PostureTarget
}

// PostureKey names a resource in a per resource target list: "database/name" or "volume/app/name".
func PostureKey(kind, app, name string) string {
	if app != "" {
		return kind + "/" + app + "/" + name
	}
	return kind + "/" + name
}

// ParsePostureTargets reads the per resource target setting (see runtimesettings.ParseResourceTargets).
func ParsePostureTargets(raw string) (map[string]PostureTarget, error) {
	parsed, err := runtimesettings.ParseResourceTargets(raw)
	if err != nil {
		return nil, err
	}
	out := make(map[string]PostureTarget, len(parsed))
	for k, v := range parsed {
		out[k] = PostureTarget{RPO: time.Duration(v.RPOHours) * time.Hour, RTO: time.Duration(v.RTOMinutes) * time.Minute}
	}
	return out, nil
}

func (t PostureTargets) forKey(key string) PostureTarget {
	out := t.Default
	if o, ok := t.PerResource[key]; ok {
		if o.RPO > 0 {
			out.RPO = o.RPO
		}
		if o.RTO > 0 {
			out.RTO = o.RTO
		}
	}
	return out
}

// PostureRow is the measured recovery posture of one resource. Nil means not measured yet.
type PostureRow struct {
	Kind    string
	AppName string
	Name    string
	State   string
	// RPOSeconds is the age of the newest good backup: the data lost if the server died now.
	RPOSeconds *int64
	// RTOSeconds is the duration of the newest passed restore drill.
	RTOSeconds       *int64
	TargetRPOSeconds int64
	TargetRTOSeconds int64
	RPOOverTarget    bool
	RTOOverTarget    bool
}

// PostureSummary aggregates the non-scratch rows.
type PostureSummary struct {
	Total           int
	OK              int
	OverTarget      int
	NoData          int
	Unprotected     int
	WorstRPOSeconds *int64
	WorstRTOSeconds *int64
}

// DerivePosture measures RPO and RTO per resource from coverage rows. Scratch rows are left out.
func DerivePosture(rows []CoverageRow, targets PostureTargets, now time.Time) ([]PostureRow, PostureSummary) {
	out := make([]PostureRow, 0, len(rows))
	var sum PostureSummary
	for _, c := range rows {
		if c.Scratch {
			continue
		}
		row := PostureRow{Kind: c.Kind, AppName: c.AppName, Name: c.Name}
		tg := targets.forKey(PostureKey(c.Kind, c.AppName, c.Name))
		row.TargetRPOSeconds, row.TargetRTOSeconds = int64(tg.RPO/time.Second), int64(tg.RTO/time.Second)
		if at, err := time.Parse(time.RFC3339, c.LastBackupAt); err == nil {
			age := int64(now.Sub(at) / time.Second)
			if age < 0 {
				age = 0
			}
			row.RPOSeconds = &age
		}
		if c.LastVerifiedDurationMS > 0 {
			s := (c.LastVerifiedDurationMS + 999) / 1000
			row.RTOSeconds = &s
		}
		row.RPOOverTarget = row.RPOSeconds != nil && row.TargetRPOSeconds > 0 && *row.RPOSeconds > row.TargetRPOSeconds
		row.RTOOverTarget = row.RTOSeconds != nil && row.TargetRTOSeconds > 0 && *row.RTOSeconds > row.TargetRTOSeconds
		switch {
		case c.State == CoverageUnprotected:
			row.State = PostureUnprotected
			sum.Unprotected++
		case row.RPOSeconds == nil || row.RTOSeconds == nil && row.TargetRTOSeconds > 0:
			row.State = PostureNoData
			sum.NoData++
		case row.RPOOverTarget || row.RTOOverTarget:
			row.State = PostureOverTarget
			sum.OverTarget++
		default:
			row.State = PostureOK
			sum.OK++
		}
		sum.Total++
		sum.WorstRPOSeconds = maxPtr(sum.WorstRPOSeconds, row.RPOSeconds)
		sum.WorstRTOSeconds = maxPtr(sum.WorstRTOSeconds, row.RTOSeconds)
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool { return postureRank(out[i].State) < postureRank(out[j].State) })
	return out, sum
}

func maxPtr(cur, v *int64) *int64 {
	if v == nil || cur != nil && *cur >= *v {
		return cur
	}
	n := *v
	return &n
}

func postureRank(state string) int {
	switch state {
	case PostureOverTarget:
		return 0
	case PostureUnprotected:
		return 1
	case PostureNoData:
		return 2
	}
	return 3
}

// MeasureThroughput is the restore speed seen by passed drills, in bytes per second. Zero means
// no drill has measured it. A drill includes scratch setup, so the figure errs on the slow side.
func MeasureThroughput(drills []DrillSummary) float64 {
	var bytes, ms int64
	for _, d := range drills {
		if d.Status != store.DrillStatusPassed || d.Bytes <= 0 || d.DurationMS <= 0 {
			continue
		}
		bytes += d.Bytes
		ms += d.DurationMS
	}
	if bytes == 0 || ms == 0 {
		return 0
	}
	return float64(bytes) / (float64(ms) / 1000)
}

// EstimateRestoreSeconds is the time to restore sizeBytes at the measured speed; ok is false when
// no drill has measured one.
func EstimateRestoreSeconds(sizeBytes int64, bytesPerSecond float64) (seconds int64, ok bool) {
	if bytesPerSecond <= 0 || sizeBytes < 0 {
		return 0, false
	}
	return int64(float64(sizeBytes)/bytesPerSecond) + 1, true
}

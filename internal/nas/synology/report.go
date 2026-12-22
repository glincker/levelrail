package synology

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// OIDs and value meanings follow Synology's DiskStation MIB Guide (system, disk and RAID MIBs under .1.3.6.1.4.1.6574).
const (
	oidSystemStatus = "1.3.6.1.4.1.6574.1.1.0"
	oidSystemTemp   = "1.3.6.1.4.1.6574.1.2.0"
	oidPowerStatus  = "1.3.6.1.4.1.6574.1.3.0"
	oidSystemFan    = "1.3.6.1.4.1.6574.1.4.1.0"
	oidCPUFan       = "1.3.6.1.4.1.6574.1.4.2.0"
	oidModel        = "1.3.6.1.4.1.6574.1.5.1.0"
	oidVersion      = "1.3.6.1.4.1.6574.1.5.3.0"
	oidDiskTable    = "1.3.6.1.4.1.6574.2.1.1"
	oidRAIDTable    = "1.3.6.1.4.1.6574.3.1.1"
)

// Levels, from best to worst.
const (
	LevelOK       = "ok"
	LevelUnknown  = "unknown"
	LevelWarning  = "warning"
	LevelCritical = "critical"
)

var levelRank = map[string]int{LevelOK: 0, LevelUnknown: 1, LevelWarning: 2, LevelCritical: 3}

var diskStatusNames = map[int64]string{1: "normal", 2: "initialized", 3: "not_initialized", 4: "system_partition_failed", 5: "crashed"}

var diskHealthNames = map[int64]string{1: "normal", 2: "warning", 3: "critical", 4: "failing"}

var raidStatusNames = map[int64]string{
	1: "normal", 2: "repairing", 3: "migrating", 4: "expanding", 5: "deleting", 6: "creating", 7: "syncing",
	8: "parity_checking", 9: "assembling", 10: "canceling", 11: "degraded", 12: "crashed", 13: "data_scrubbing",
	14: "deploying", 15: "undeploying", 16: "mounting_cache", 17: "unmounting_cache", 18: "expanding_unfinished_shr",
	19: "converting_shr_to_pool", 20: "migrating_shr", 21: "unknown",
}

// Thresholds decide when a temperature or a full volume is flagged.
type Thresholds struct {
	DiskTempWarnC     int
	DiskTempCritC     int
	VolumeWarnPercent int
	VolumeCritPercent int
}

// System is the chassis summary.
type System struct {
	Model        string `json:"model,omitempty"`
	Version      string `json:"version,omitempty"`
	TemperatureC int    `json:"temperature_c,omitempty"`
	Status       string `json:"status"`
}

// Disk is one drive.
type Disk struct {
	Name         string `json:"name"`
	Model        string `json:"model,omitempty"`
	Status       string `json:"status"`
	Health       string `json:"health,omitempty"`
	TemperatureC int    `json:"temperature_c,omitempty"`
	Level        string `json:"level"`
}

// Volume is one volume or storage pool.
type Volume struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	TotalBytes  uint64 `json:"total_bytes"`
	FreeBytes   uint64 `json:"free_bytes"`
	UsedPercent int    `json:"used_percent"`
	Level       string `json:"level"`
}

// Report is one reading of a NAS.
type Report struct {
	Status   string   `json:"status"`
	Problems []string `json:"problems"`
	System   System   `json:"system"`
	Disks    []Disk   `json:"disks"`
	Volumes  []Volume `json:"volumes"`
}

// Read opens a session with dial and reads the whole report.
func Read(ctx context.Context, dial Dialer, cfg Config, th Thresholds) (Report, error) {
	s, err := dial(ctx, cfg)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = s.Close() }()

	sys, err := s.Get([]string{oidSystemStatus, oidSystemTemp, oidPowerStatus, oidSystemFan, oidCPUFan, oidModel, oidVersion})
	if err != nil {
		return Report{}, err
	}
	disks, err := s.Walk(oidDiskTable)
	if err != nil {
		return Report{}, err
	}
	raids, err := s.Walk(oidRAIDTable)
	if err != nil {
		return Report{}, err
	}
	return build(sys, disks, raids, th), nil
}

func build(sys, diskVars, raidVars map[string]any, th Thresholds) Report {
	r := Report{Status: LevelOK, Problems: []string{}, Disks: []Disk{}, Volumes: []Volume{}}
	r.System = System{Model: str(sys[oidModel]), Version: str(sys[oidVersion]), TemperatureC: int(num(sys[oidSystemTemp])), Status: LevelUnknown}
	if _, ok := sys[oidSystemStatus]; ok {
		r.System.Status = LevelOK
	}
	for _, c := range []struct{ oid, what string }{
		{oidSystemStatus, "system partition"}, {oidPowerStatus, "power supply"}, {oidSystemFan, "system fan"}, {oidCPUFan, "CPU fan"},
	} {
		if num(sys[c.oid]) == 2 {
			r.System.Status = LevelCritical
			r.flag(LevelCritical, c.what+" failed")
		}
	}

	for _, row := range rows(diskVars, oidDiskTable) {
		d := Disk{
			Name: str(row[12]), Model: str(row[3]), TemperatureC: int(num(row[6])),
			Status: name(diskStatusNames, num(row[5])), Level: LevelOK,
		}
		if d.Name == "" {
			d.Name = str(row[2])
		}
		switch num(row[5]) {
		case 1, 2:
		case 3:
			d.Level = worst(d.Level, LevelWarning)
		case 4, 5:
			d.Level = LevelCritical
		default:
			d.Level = LevelUnknown
		}
		// Health exists only on DSM 7.1 and later, so an absent value is not a problem.
		if h := num(row[13]); h != 0 {
			d.Health = name(diskHealthNames, h)
			switch h {
			case 2:
				d.Level = worst(d.Level, LevelWarning)
			case 3, 4:
				d.Level = LevelCritical
			}
		}
		switch {
		case th.DiskTempCritC > 0 && d.TemperatureC >= th.DiskTempCritC:
			d.Level = LevelCritical
		case th.DiskTempWarnC > 0 && d.TemperatureC >= th.DiskTempWarnC:
			d.Level = worst(d.Level, LevelWarning)
		}
		r.flag(d.Level, fmt.Sprintf("disk %s: status %s, %d C", d.Name, d.Status, d.TemperatureC))
		r.Disks = append(r.Disks, d)
	}

	for _, row := range rows(raidVars, oidRAIDTable) {
		v := Volume{
			Name: str(row[2]), Status: name(raidStatusNames, num(row[3])),
			FreeBytes: unum(row[4]), TotalBytes: unum(row[5]), Level: LevelOK,
		}
		if v.TotalBytes > 0 && v.FreeBytes <= v.TotalBytes {
			v.UsedPercent = int(float64(v.TotalBytes-v.FreeBytes) / float64(v.TotalBytes) * 100)
		}
		switch num(row[3]) {
		case 11, 12:
			v.Level = LevelCritical
		case 2:
			v.Level = LevelWarning
		case 0, 21:
			v.Level = LevelUnknown
		}
		// A storage pool reports all its space as allocated, so only volumes are judged on fill.
		if !strings.HasPrefix(strings.ToLower(v.Name), "storage pool") {
			switch {
			case th.VolumeCritPercent > 0 && v.UsedPercent >= th.VolumeCritPercent:
				v.Level = LevelCritical
			case th.VolumeWarnPercent > 0 && v.UsedPercent >= th.VolumeWarnPercent:
				v.Level = worst(v.Level, LevelWarning)
			}
		}
		r.flag(v.Level, fmt.Sprintf("%s: status %s, %d%% used", v.Name, v.Status, v.UsedPercent))
		r.Volumes = append(r.Volumes, v)
	}

	// A walk can end without error on GenErr or AuthorizationError, so missing data is never healthy.
	for _, m := range []struct {
		missing bool
		what    string
	}{
		{sys[oidSystemStatus] == nil, "system status"}, {len(r.Disks) == 0, "disk data"}, {len(r.Volumes) == 0, "volume data"},
	} {
		if m.missing {
			r.flag(LevelUnknown, "the NAS returned no "+m.what+", check the SNMP user's read access")
		}
	}
	return r
}

func (r *Report) flag(level, problem string) {
	if level == LevelOK {
		return
	}
	r.Status = worst(r.Status, level)
	r.Problems = append(r.Problems, problem)
}

func worst(a, b string) string {
	if levelRank[b] > levelRank[a] {
		return b
	}
	return a
}

// rows groups a walked table into rows of column to value, ordered by row index.
func rows(vars map[string]any, table string) []map[int]any {
	byIndex := map[int]map[int]any{}
	for oid, v := range vars {
		rest, ok := strings.CutPrefix(oid, table+".")
		if !ok {
			continue
		}
		col, idx, ok := strings.Cut(rest, ".")
		c, errCol := strconv.Atoi(col)
		i, errIdx := strconv.Atoi(idx)
		if !ok || errCol != nil || errIdx != nil {
			continue
		}
		if byIndex[i] == nil {
			byIndex[i] = map[int]any{}
		}
		byIndex[i][c] = v
	}
	indexes := make([]int, 0, len(byIndex))
	for i := range byIndex {
		indexes = append(indexes, i)
	}
	slices.Sort(indexes)
	out := make([]map[int]any, 0, len(indexes))
	for _, i := range indexes {
		out = append(out, byIndex[i])
	}
	return out
}

func name(names map[int64]string, v int64) string {
	if s, ok := names[v]; ok {
		return s
	}
	return "unknown"
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func num(v any) int64 {
	n, _ := v.(int64)
	return n
}

func unum(v any) uint64 {
	switch n := v.(type) {
	case uint64:
		return n
	case int64:
		if n > 0 {
			return uint64(n)
		}
	}
	return 0
}

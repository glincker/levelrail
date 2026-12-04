package scheduledtask

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Runtime setting keys and env seeds for the spark-submit job preset.
const (
	KeySparkMemoryLimitMB    = "jobs.spark_memory_limit_mb"
	EnvSparkMemoryLimitMB    = "APP_JOBS_SPARK_MEMORY_LIMIT_MB"
	KeySparkDriverMemoryPct  = "jobs.spark_driver_memory_percent"
	EnvSparkDriverMemoryPct  = "APP_JOBS_SPARK_DRIVER_MEMORY_PERCENT"
	KeySparkTimeoutSeconds   = "jobs.spark_timeout_seconds"
	EnvSparkTimeoutSeconds   = "APP_JOBS_SPARK_TIMEOUT_SECONDS"
	KeySparkBackoffLimit     = "jobs.spark_backoff_limit"
	EnvSparkBackoffLimit     = "APP_JOBS_SPARK_BACKOFF_LIMIT"
	KeySparkLogRetentionDays = "jobs.spark_log_retention_days"
	EnvSparkLogRetentionDays = "APP_JOBS_SPARK_LOG_RETENTION_DAYS"
	sparkSubmitBin           = "/opt/spark/bin/spark-submit"
	DefaultSparkLogDir       = "/opt/spark/work-dir/logs"
	defaultSparkMaster       = "local[2]"
	// The prune only touches regular files of this preset's naming pattern in the log dir
	// (find -type f never matches a symlink) and always spares the log it just wrote.
	sparkLogScript = `dir="$1"; name="$2"; days="$3"; shift 3; mkdir -p "$dir" || exit 1; log="$dir/$name-$(date -u +%Y%m%dT%H%M%SZ).log"; echo "driver log: $log"; "$@" >"$log" 2>&1; rc=$?; if [ "$days" -gt 0 ]; then find "$dir" -maxdepth 1 -type f -name "$name-????????T??????Z.log" ! -name "${log##*/}" -mtime +"$days" -delete; fi; cat "$log"; exit $rc`
)

var sparkMasterPattern = regexp.MustCompile(`^local(\[([0-9]+|\*)\])?$`)

// SparkSubmit is the spark-submit job preset: local mode only, so the job
// needs no cluster, socket or privileged container.
type SparkSubmit struct {
	// Application is the job file path inside the app's image or volume.
	Application string   `json:"application"`
	Args        []string `json:"args,omitempty"`
	// Master is local, local[N] or local[*]; empty means local[2].
	Master string `json:"master,omitempty"`
	// LogDir is where the driver log lands; it must sit on one of the app's volumes.
	LogDir string `json:"log_dir,omitempty"`
}

// SparkDefaults are the live runtime setting values a preset starts from.
type SparkDefaults struct {
	MemoryLimitMB int
	DriverPercent int
	TimeoutSecs   int
	// LogRetentionDays prunes driver logs older than this; 0 keeps them all.
	LogRetentionDays int
}

// SparkPlan is what the preset resolves to for one job.
type SparkPlan struct {
	Command       []string
	MemoryLimitMB int
	TimeoutSecs   int
}

// Plan validates the preset and builds the fresh-mode command line. memoryMB
// and timeoutSecs are the job's own values, 0 meaning use the defaults.
func (s SparkSubmit) Plan(jobName string, memoryMB, timeoutSecs int, d SparkDefaults) (SparkPlan, error) {
	app := strings.TrimSpace(s.Application)
	if app == "" || strings.HasPrefix(app, "-") {
		return SparkPlan{}, errors.New("spark.application is required and must be a file path")
	}
	master := s.Master
	if master == "" {
		master = defaultSparkMaster
	}
	if !sparkMasterPattern.MatchString(master) {
		return SparkPlan{}, errors.New("spark.master must be local, local[N] or local[*]")
	}
	for _, a := range s.Args {
		if strings.TrimSpace(a) == "" {
			return SparkPlan{}, errors.New("spark.args must not contain empty arguments")
		}
	}
	name := sparkSafeName(jobName)
	logDir := s.LogDir
	if logDir == "" {
		logDir = DefaultSparkLogDir
	}
	if !strings.HasPrefix(logDir, "/") || strings.Contains(logDir, "..") {
		return SparkPlan{}, errors.New("spark.log_dir must be an absolute path without parent segments")
	}
	if memoryMB <= 0 {
		memoryMB = d.MemoryLimitMB
	}
	if timeoutSecs <= 0 {
		timeoutSecs = d.TimeoutSecs
	}
	if memoryMB <= 0 || d.DriverPercent <= 0 {
		return SparkPlan{}, errors.New("spark memory settings are not configured")
	}
	// The rest of the container cap is left to JVM off-heap and Python workers.
	driverMB := memoryMB * d.DriverPercent / 100
	cmd := []string{"/bin/sh", "-c", sparkLogScript, "spark-log", logDir, name, strconv.Itoa(max(d.LogRetentionDays, 0)), sparkSubmitBin,
		"--master", master, "--driver-memory", strconv.Itoa(driverMB) + "m", app}
	cmd = append(cmd, s.Args...)
	return SparkPlan{Command: cmd, MemoryLimitMB: memoryMB, TimeoutSecs: timeoutSecs}, nil
}

// sparkSafeName keeps the log file name free of glob and path characters so the
// retention pattern can only match this preset's own files.
func sparkSafeName(n string) string {
	if n == "" {
		return "spark"
	}
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, n)
}

// SparkDriverLogPath reads the log path the preset script prints on its first
// output line; empty when the run did not come from the preset.
func SparkDriverLogPath(output string) string {
	first, _, _ := strings.Cut(output, "\n")
	p, ok := strings.CutPrefix(first, "driver log: ")
	if !ok || !strings.HasPrefix(p, "/") || !strings.HasSuffix(p, ".log") || strings.Contains(p, "..") {
		return ""
	}
	return p
}

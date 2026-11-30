package supplychain

import (
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/build"
)

// Environment variables ConfigFromEnv reads.
const (
	EnvScanEnabled   = "APP_SCAN_ENABLED"
	EnvScanner       = "APP_SCANNER"
	EnvScannerImage  = "APP_SCANNER_IMAGE"
	EnvScanTimeout   = "APP_SCAN_TIMEOUT"
	EnvPullTimeout   = "APP_SCAN_PULL_TIMEOUT"
	EnvScanMemoryMB  = "APP_SCAN_MEMORY_MB"
	EnvScanCPUs      = "APP_SCAN_CPUS"
	EnvOverrideTTL   = "APP_SCAN_OVERRIDE_TTL"
	EnvKeepPerApp    = "APP_SBOM_KEEP_PER_APP"
	EnvSweepInterval = "APP_SCAN_SWEEP_INTERVAL"
	EnvFailClosed    = "APP_SUPPLYCHAIN_FAIL_CLOSED"
	// EnvScanDefaultEnabled and EnvScanDefaultGate only seed the instance default; a saved value wins.
	EnvScanDefaultEnabled = "APP_SCAN_DEFAULT_ENABLED"
	EnvScanDefaultGate    = "APP_SCAN_DEFAULT_GATE"
)

// Default scanner images, pinned by digest so a moved tag cannot swap the
// tool that judges your images. Override with APP_SCANNER_IMAGE.
const (
	DefaultTrivyImage = "docker.io/aquasec/trivy:0.65.0@sha256:a22415a38938a56c379387a8163fcb0ce38b10ace73e593475d3658d578b2436"
	DefaultGrypeImage = "docker.io/anchore/grype:v0.99.1@sha256:aeaded256cc61f162774b1c0e19f44e1787d0ae7cdc8e8917e9ea2528375090e"
)

// ImagePinnedByDigest reports whether ref carries an @sha256: digest of the right length.
func ImagePinnedByDigest(ref string) bool {
	_, d, ok := strings.Cut(strings.TrimSpace(ref), "@sha256:")
	if !ok || len(d) != 64 {
		return false
	}
	for _, c := range d {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// Config holds every supply chain threshold. ConfigFromEnv fills defaults.
type Config struct {
	// BuildAttest reports whether Dockerfile builds produce SBOMs at all.
	BuildAttest bool
	// Enabled is the server kill switch: false refuses every scan.
	Enabled     bool
	Scanner     string
	Image       string
	Timeout     time.Duration
	PullTimeout time.Duration
	MemoryMB    int64
	CPUs        float64
	OverrideTTL time.Duration
	// KeepPerApp is how many recent SBOM documents are kept per app.
	KeepPerApp    int
	SweepInterval time.Duration
	// FailClosed denies blocking-mode releases when the scan is missing.
	FailClosed bool
	// DefaultEnabled and DefaultGate seed the instance default policy for apps without their own.
	DefaultEnabled bool
	DefaultGate    GateMode
}

// ConfigFromEnv reads Config from lookup (os.LookupEnv in production).
// Unset or malformed values fall back to the defaults.
func ConfigFromEnv(lookup func(string) (string, bool), logger *slog.Logger) Config {
	if logger == nil {
		logger = slog.Default()
	}
	r := envReader{lookup: lookup, logger: logger}
	scanner := strings.ToLower(r.str(EnvScanner, ScannerTrivy))
	image := DefaultTrivyImage
	switch scanner {
	case ScannerTrivy:
	case ScannerGrype:
		image = DefaultGrypeImage
	default:
		logger.Warn("supplychain: unknown scanner, using trivy", slog.String("env", EnvScanner), slog.String("value", scanner))
		scanner = ScannerTrivy
	}
	rawGate, _ := r.raw(EnvScanDefaultGate)
	defGate, gateErr := ParseGateMode(rawGate)
	if gateErr != nil {
		r.bad(EnvScanDefaultGate, rawGate)
		defGate = GateOff
	}
	return Config{
		DefaultEnabled: r.boolean(EnvScanDefaultEnabled, false),
		DefaultGate:    defGate,
		BuildAttest:    r.boolean(build.EnvAttest, false),
		Enabled:        r.boolean(EnvScanEnabled, true),
		Scanner:        scanner,
		Image:          r.str(EnvScannerImage, image),
		Timeout:        r.duration(EnvScanTimeout, 5*time.Minute),
		PullTimeout:    r.duration(EnvPullTimeout, 10*time.Minute),
		MemoryMB:       int64(r.integer(EnvScanMemoryMB, 1024)),
		CPUs:           r.float(EnvScanCPUs, 1.0),
		OverrideTTL:    r.duration(EnvOverrideTTL, time.Hour),
		KeepPerApp:     r.integer(EnvKeepPerApp, 20),
		SweepInterval:  r.duration(EnvSweepInterval, time.Hour),
		FailClosed:     r.boolean(EnvFailClosed, false),
	}
}

type envReader struct {
	lookup func(string) (string, bool)
	logger *slog.Logger
}

func (r envReader) raw(key string) (string, bool) {
	v, ok := r.lookup(key)
	v = strings.TrimSpace(v)
	return v, ok && v != ""
}

func (r envReader) bad(key, v string) {
	r.logger.Warn("supplychain: ignoring malformed setting", slog.String("env", key), slog.String("value", v))
}

func (r envReader) str(key, def string) string {
	if v, ok := r.raw(key); ok {
		return v
	}
	return def
}

func (r envReader) boolean(key string, def bool) bool {
	v, ok := r.raw(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		r.bad(key, v)
		return def
	}
	return b
}

func (r envReader) integer(key string, def int) int {
	v, ok := r.raw(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		r.bad(key, v)
		return def
	}
	return n
}

func (r envReader) float(key string, def float64) float64 {
	v, ok := r.raw(key)
	if !ok {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f <= 0 {
		r.bad(key, v)
		return def
	}
	return f
}

func (r envReader) duration(key string, def time.Duration) time.Duration {
	v, ok := r.raw(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		r.bad(key, v)
		return def
	}
	return d
}

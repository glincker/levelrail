package k8srelay

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Limits holds every numeric threshold the relay applies. Logic reads these
// values only; DefaultLimits is the single place defaults live.
type Limits struct {
	MaxInflight       int
	MaxStreams        int
	BodyReadTimeout   time.Duration
	RPS               float64
	Burst             int
	MaxRequestBytes   int64
	MaxResponseBytes  int64
	RequestTimeout    time.Duration
	StreamIdleTimeout time.Duration
	StreamMaxLifetime time.Duration
	MaxLogTailLines   int
	MaxURLBytes       int
	MaxSelectorBytes  int
	MaxLineBytes      int
	Pod               PodLimits
}

// PodLimits bounds workload bodies.
type PodLimits struct {
	MaxContainers    int
	MaxEnvVars       int
	MaxVolumes       int
	MaxImageRefBytes int
}

// DefaultLimits returns the seed values that settings and env override.
func DefaultLimits() Limits {
	return Limits{
		MaxInflight:       16,
		MaxStreams:        8,
		BodyReadTimeout:   10 * time.Second,
		RPS:               10,
		Burst:             20,
		MaxRequestBytes:   1 << 20,
		MaxResponseBytes:  8 << 20,
		RequestTimeout:    15 * time.Second,
		StreamIdleTimeout: 60 * time.Second,
		StreamMaxLifetime: 30 * time.Minute,
		MaxLogTailLines:   2000,
		MaxURLBytes:       2048,
		MaxSelectorBytes:  512,
		MaxLineBytes:      256 << 10,
		Pod: PodLimits{
			MaxContainers:    16,
			MaxEnvVars:       256,
			MaxVolumes:       64,
			MaxImageRefBytes: 512,
		},
	}
}

// Validate rejects zero or negative values so a bad setting fails loudly.
func (l Limits) Validate() error {
	ints := map[string]int64{
		"max_inflight": int64(l.MaxInflight), "max_streams": int64(l.MaxStreams), "body_read_timeout": int64(l.BodyReadTimeout), "burst": int64(l.Burst),
		"max_request_bytes": l.MaxRequestBytes, "max_response_bytes": l.MaxResponseBytes,
		"max_log_tail_lines": int64(l.MaxLogTailLines), "max_url_bytes": int64(l.MaxURLBytes),
		"max_selector_bytes": int64(l.MaxSelectorBytes), "max_line_bytes": int64(l.MaxLineBytes),
		"max_containers": int64(l.Pod.MaxContainers), "max_env_vars": int64(l.Pod.MaxEnvVars),
		"max_volumes": int64(l.Pod.MaxVolumes), "max_image_ref_bytes": int64(l.Pod.MaxImageRefBytes),
		"request_timeout": int64(l.RequestTimeout), "stream_idle_timeout": int64(l.StreamIdleTimeout),
		"stream_max_lifetime": int64(l.StreamMaxLifetime),
	}
	for name, v := range ints {
		if v <= 0 {
			return fmt.Errorf("k8srelay: limit %s must be positive", name)
		}
	}
	if math.IsNaN(l.RPS) || math.IsInf(l.RPS, 0) || l.RPS <= 0 {
		return fmt.Errorf("k8srelay: limit rps must be positive")
	}
	return nil
}

// LimitsFromEnv overlays APP_K8S_RELAY_* values on DefaultLimits. An unset or
// empty variable keeps the default; an unparsable or non-positive one is an error.
func LimitsFromEnv(getenv func(string) string) (Limits, error) {
	l := DefaultLimits()
	var firstErr error
	setInt := func(name string, dst *int) {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("k8srelay: %s: %w", name, err)
			}
			*dst = n
		}
	}
	setInt64 := func(name string, dst *int64) {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("k8srelay: %s: %w", name, err)
			}
			*dst = n
		}
	}
	setDur := func(name string, dst *time.Duration) {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("k8srelay: %s: %w", name, err)
			}
			*dst = d
		}
	}
	setInt("APP_K8S_RELAY_MAX_INFLIGHT", &l.MaxInflight)
	setInt("APP_K8S_RELAY_MAX_STREAMS", &l.MaxStreams)
	setDur("APP_K8S_RELAY_BODY_READ_TIMEOUT", &l.BodyReadTimeout)
	setInt("APP_K8S_RELAY_BURST", &l.Burst)
	setInt("APP_K8S_RELAY_MAX_LOG_TAIL_LINES", &l.MaxLogTailLines)
	setInt("APP_K8S_RELAY_MAX_URL_BYTES", &l.MaxURLBytes)
	setInt("APP_K8S_RELAY_MAX_SELECTOR_BYTES", &l.MaxSelectorBytes)
	setInt("APP_K8S_RELAY_MAX_LINE_BYTES", &l.MaxLineBytes)
	setInt("APP_K8S_RELAY_MAX_CONTAINERS", &l.Pod.MaxContainers)
	setInt("APP_K8S_RELAY_MAX_ENV_VARS", &l.Pod.MaxEnvVars)
	setInt("APP_K8S_RELAY_MAX_VOLUMES", &l.Pod.MaxVolumes)
	setInt("APP_K8S_RELAY_MAX_IMAGE_REF_BYTES", &l.Pod.MaxImageRefBytes)
	setInt64("APP_K8S_RELAY_MAX_REQUEST_BYTES", &l.MaxRequestBytes)
	setInt64("APP_K8S_RELAY_MAX_RESPONSE_BYTES", &l.MaxResponseBytes)
	setDur("APP_K8S_RELAY_REQUEST_TIMEOUT", &l.RequestTimeout)
	setDur("APP_K8S_RELAY_STREAM_IDLE_TIMEOUT", &l.StreamIdleTimeout)
	setDur("APP_K8S_RELAY_STREAM_MAX_LIFETIME", &l.StreamMaxLifetime)
	if v := strings.TrimSpace(getenv("APP_K8S_RELAY_RPS")); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("k8srelay: APP_K8S_RELAY_RPS: %w", err)
		}
		l.RPS = f
	}
	if firstErr != nil {
		return Limits{}, firstErr
	}
	if err := l.Validate(); err != nil {
		return Limits{}, err
	}
	return l, nil
}

// ConfigFromEnv reads the scope flags the install manifest sets.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	var c Config
	for _, ns := range strings.Split(getenv("APP_K8S_RELAY_NAMESPACES"), ",") {
		if ns = strings.TrimSpace(ns); ns != "" {
			c.Namespaces = append(c.Namespaces, ns)
		}
	}
	list := func(name string) []string {
		var out []string
		for _, s := range strings.Split(getenv(name), ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	c.ServiceAccount = strings.TrimSpace(getenv("APP_K8S_RELAY_SERVICE_ACCOUNT"))
	c.AllowedSecrets = list("APP_K8S_RELAY_ALLOWED_SECRETS")
	c.IngressAnnotations = list("APP_K8S_RELAY_INGRESS_ANNOTATIONS")
	for name, dst := range map[string]*bool{
		"APP_K8S_RELAY_WRITES":                 &c.Writes,
		"APP_K8S_RELAY_CLUSTER_READ":           &c.ClusterRead,
		"APP_K8S_RELAY_ALLOW_SA_TOKEN":         &c.AllowServiceAccountToken,
		"APP_K8S_RELAY_ALLOW_DOCKER_CONFIG":    &c.AllowDockerConfig,
		"APP_K8S_RELAY_ALLOW_SERVICE_EXPOSURE": &c.AllowServiceExposure,
	} {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return Config{}, fmt.Errorf("k8srelay: %s: %w", name, err)
			}
			*dst = b
		}
	}
	return c, c.Validate()
}

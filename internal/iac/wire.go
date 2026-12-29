package iac

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"

	"github.com/glincker/levelrail/internal/monitor"
)

// Doer performs one JSON request against the control plane REST API. The
// CLI implements it over HTTP with the caller's token; the server
// implements it in process with the caller's own credentials, so per
// resource authorization applies to every call either way.
type Doer interface {
	Do(ctx context.Context, method, path string, body, out any) error
}

// StatusError is a non-2xx API answer.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Message) }

// IsDenied reports whether err is an authorization failure.
func IsDenied(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && (se.Status == http.StatusForbidden || se.Status == http.StatusUnauthorized)
}

// IsNotFound reports whether err is a 404.
func IsNotFound(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Status == http.StatusNotFound
}

// IsFeatureOff reports whether err is the 404 a gated endpoint answers while
// its beta feature is disabled.
func IsFeatureOff(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Status == http.StatusNotFound && strings.Contains(se.Message, "feature is off by default")
}

func esc(s string) string { return url.PathEscape(s) }

type wireProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type wireEnvironment struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
}

type wireTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type wireNode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type wireDatabase struct {
	Name      string `json:"name"`
	Engine    string `json:"engine"`
	Version   string `json:"version"`
	ProjectID string `json:"project_id,omitempty"`
	NodeID    string `json:"node_id,omitempty"`
	Pooler    bool   `json:"pooler_enabled,omitempty"`
	PoolSize  int    `json:"pooler_pool_size,omitempty"`
	MaxConn   int    `json:"pooler_max_client_conn,omitempty"`
	// Backup fields are read-only here; PUT .../backup-schedule writes them.
	BackupTargetID   string `json:"backup_target_id,omitempty"`
	BackupSchedule   string `json:"backup_schedule,omitempty"`
	BackupRetain     int    `json:"backup_retain,omitempty"`
	BackupRetainDays int    `json:"backup_retain_days,omitempty"`
}

type wireApp struct {
	Name               string                    `json:"name"`
	Image              string                    `json:"image"`
	RegistryCredential string                    `json:"registry_credential,omitempty"`
	Port               int                       `json:"port"`
	HostPort           *int                      `json:"host_port,omitempty"`
	PublishedPorts     []store.PublishedPort     `json:"published_ports,omitempty"`
	BindAddress        string                    `json:"bind_address"`
	Domains            []string                  `json:"domains,omitempty"`
	Env                map[string]string         `json:"env,omitempty"`
	SecretEnv          []string                  `json:"secret_env,omitempty"`
	VaultEnv           map[string]map[string]any `json:"vault_env,omitempty"`
	Resources          *store.ServiceResources   `json:"resources,omitempty"`
	Health             *store.ServiceHealth      `json:"health,omitempty"`
	Hooks              *store.ServiceHooks       `json:"hooks,omitempty"`
	Strategy           string                    `json:"strategy"`
	Replicas           int                       `json:"replicas"`
	Labels             map[string]string         `json:"labels,omitempty"`
	Command            []string                  `json:"command,omitempty"`
	Entrypoint         []string                  `json:"entrypoint,omitempty"`
	ProjectID          string                    `json:"project_id,omitempty"`
	EnvironmentID      string                    `json:"environment_id,omitempty"`
	Tags               []string                  `json:"tags,omitempty"`
	Volumes            []map[string]any          `json:"volumes,omitempty"`
	BindMounts         []map[string]any          `json:"bind_mounts,omitempty"`
	Egress             map[string]any            `json:"egress,omitempty"`
	EnvDirty           bool                      `json:"env_dirty"`
	DatabaseEnv        map[string]wireDBRef      `json:"database_env,omitempty"`
	Tolerations        []placement.Toleration    `json:"tolerations,omitempty"`
	Affinity           *placement.Affinity       `json:"affinity,omitempty"`
	DNSNames           []string                  `json:"dns_names,omitempty"`
}

type wireDBRef struct {
	Database string `json:"database"`
	Field    string `json:"field"`
}

type wireSecretKey struct {
	Key string `json:"key"`
}

type wirePipeline struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Enabled bool   `json:"enabled"`
	YAML    string `json:"yaml"`
}

type wireAlert struct {
	ID                    string  `json:"id"`
	Name                  string  `json:"name"`
	Kind                  string  `json:"kind"`
	ChannelID             string  `json:"channel_id,omitempty"`
	Metric                string  `json:"metric,omitempty"`
	Comparator            string  `json:"comparator,omitempty"`
	Threshold             float64 `json:"threshold"`
	ForDuration           string  `json:"for_duration,omitempty"`
	RestartCountThreshold int     `json:"restart_count_threshold"`
	RestartWindow         string  `json:"restart_window,omitempty"`
	Enabled               bool    `json:"enabled"`
}

type wireChannel struct {
	ID                       string `json:"id"`
	Name                     string `json:"name"`
	Kind                     string `json:"kind"`
	NotifyURL                string `json:"notify_url"`
	Enabled                  bool   `json:"enabled"`
	InteractiveApprovals     bool   `json:"interactive_approvals"`
	NotifyDeviceLogin        bool   `json:"notify_device_login"`
	NotifyDeviceLoginExpired bool   `json:"notify_device_login_expired"`
	ProjectID                string `json:"project_id"`
	MessageTemplate          string `json:"message_template"`
}

type wireMonitor struct {
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	Kind            string                `json:"kind"`
	IntervalSeconds int                   `json:"interval_seconds"`
	TimeoutMS       int                   `json:"timeout_ms"`
	Enabled         bool                  `json:"enabled"`
	URL             string                `json:"url"`
	Method          string                `json:"method"`
	HeaderNames     []string              `json:"header_names"`
	Expect          []monitor.StatusRange `json:"expect"`
	Contains        string                `json:"contains"`
	FollowRedirects bool                  `json:"follow_redirects"`
	Host            string                `json:"host"`
	Port            int                   `json:"port"`
	GraceSeconds    int                   `json:"grace_seconds"`
	WarnDays        int                   `json:"warn_days"`
	CritDays        int                   `json:"crit_days"`
	StatusLink      bool                  `json:"status_link"`
	NodeID          string                `json:"node_id"`
	Locations       []string              `json:"locations"`
}

type wireLB struct {
	Configured bool           `json:"configured"`
	Config     map[string]any `json:"config,omitempty"`
}

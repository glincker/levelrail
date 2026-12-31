// Package vmruntime holds host-side state for the managed VM.
package vmruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime/guest"
	"github.com/glincker/levelrail/internal/vmruntime/lima"
)

// SchemaVersion is bumped when the file layout changes incompatibly.
const SchemaVersion = 1

// Env names. Env only seeds the file at init; the stored value wins afterwards.
const (
	EnvExperimental    = "APP_VM_EXPERIMENTAL" // gates the build-only node
	EnvEnabled         = "APP_VM_ENABLED"      // the vm commands are on unless this is off
	EnvMemoryMiB       = "APP_VM_MEMORY_MIB"
	EnvCPUs            = "APP_VM_CPUS"
	EnvDiskGiB         = "APP_VM_DISK_GIB"
	EnvMemoryMaxPct    = "APP_VM_MEMORY_MAX_PERCENT"
	EnvMemoryMinMiB    = "APP_VM_MEMORY_MIN_MIB"
	EnvBootTimeout     = "APP_VM_BOOT_TIMEOUT"
	EnvDashboardPort   = "APP_VM_DASHBOARD_PORT"
	EnvIngressPort     = "APP_VM_INGRESS_PORT"
	EnvUpgradeHealth   = "APP_VM_UPGRADE_HEALTH_TIMEOUT"
	EnvSocketPathMax   = "APP_VM_SOCKET_PATH_MAX"
	EnvSharesMax       = "APP_VM_SHARES_MAX"
	EnvDockerSocket    = "APP_VM_DOCKER_SOCKET"
	EnvRecheckSec      = "APP_VM_ISOLATION_RECHECK_SEC"
	EnvWatchListErrors = "APP_VM_WATCH_LIST_ERRORS"
	DefaultBootTimeout = 180 * time.Second
	// DefaultUpgradeHealth is how long vm upgrade waits for the new control plane before rolling back.
	DefaultUpgradeHealth = 5 * time.Minute
	// DefaultSocketPathMax is the unix socket path limit on macOS (sun_path, with its NUL).
	DefaultSocketPathMax = 104
	// DefaultWatchListErrors is how many failed VM listings in a row the watcher tolerates.
	DefaultWatchListErrors = 3
)

// Guest names the host side reaches over limactl.
const (
	Instance  = "levelrail"
	TokenPath = "/var/lib/levelrail/data/desktop-token" //nolint:gosec // a guest file path, not a credential
	// ExchangePath and SessionCookie mirror internal/desktopmode.
	ExchangePath  = "/api/desktop/exchange"
	SessionCookie = "session_token"
)

// DashboardHost is the only host name desktop mode serves on, so cookies stay
// host-only and never leak across other localhost ports.
const DashboardHost = "levelrail.localhost"

// DashboardURL is the URL users and the desktop shell open for a dashboard port.
func DashboardURL(port int) string { return "http://" + DashboardHost + ":" + strconv.Itoa(port) + "/" }

// Applied is what the running instance was last started with, so status can
// show settings that wait for a restart.
type Applied struct {
	MemoryMiB     int `json:"memory_mib"`
	CPUs          int `json:"cpus"`
	DiskGiB       int `json:"disk_gib"`
	DashboardPort int `json:"dashboard_port"`
	IngressPort   int `json:"ingress_port"`
	// Shares are the folders mounted at that start.
	Shares       []Share `json:"shares,omitempty"`
	DockerSocket bool    `json:"docker_socket,omitempty"`
	RecheckSec   int     `json:"isolation_recheck_seconds,omitempty"`
	// Network is the work network access in effect.
	Network *AppliedNetwork `json:"network,omitempty"`
}

// Recheck is the last isolation check the host ran while the Docker socket was on.
type Recheck struct {
	At     string `json:"at"`
	Result string `json:"result"` // pass or fail
	Detail string `json:"detail,omitempty"`
}

// Share is one opted-in host folder, always mounted read-only.
type Share struct {
	HostPath  string `json:"host_path"`
	GuestPath string `json:"guest_path"`
	// Identity pins the folder object chosen at `vm share add`.
	Identity string `json:"identity,omitempty"`
}

// Settings is the host settings file. Ports are host loopback ports.
type Settings struct {
	Version       int      `json:"version"`
	MemoryMiB     int      `json:"memory_mib"`
	CPUs          int      `json:"cpus"`
	DiskGiB       int      `json:"disk_gib"`
	DashboardPort int      `json:"dashboard_port"`
	IngressPort   int      `json:"ingress_port"`
	Applied       *Applied `json:"applied,omitempty"`
	// Shares is empty unless the user opts in with `vm share add`.
	Shares    []Share `json:"shares,omitempty"`
	SharesMax int     `json:"shares_max,omitempty"`
	// DockerSocket gives the Mac's docker CLI the guest engine. Off unless the user opts in.
	DockerSocket bool     `json:"docker_socket,omitempty"`
	RecheckSec   int      `json:"isolation_recheck_seconds,omitempty"`
	LastRecheck  *Recheck `json:"last_recheck,omitempty"`
	// WatchListErrors is seeded from env at init; the stored value wins.
	WatchListErrors int `json:"watch_list_errors,omitempty"`
	// StartingUntil marks a start in progress, when a recheck would see a half provisioned guest.
	StartingUntil string `json:"starting_until,omitempty"`
	// UpgradeHealth is a Go duration, seeded from env at init; the stored value wins.
	UpgradeHealth string `json:"upgrade_health_timeout,omitempty"`
	// First boot limits and the setup attempt count, seeded from env at init; the stored values win.
	FirstBootTimeout string `json:"first_boot_timeout,omitempty"`
	FirstBootMax     string `json:"first_boot_max,omitempty"`
	FirstBootStall   string `json:"first_boot_stall,omitempty"`
	SetupAttempts    int    `json:"setup_attempts,omitempty"`
	// Setup is set while setup is unfinished.
	Setup *Setup `json:"setup,omitempty"`
	// Rebuilt means the file was rebuilt and it is unknown what the VM holds, until a start completes.
	Rebuilt bool `json:"rebuilt,omitempty"`
	// PackageMirror replaces the guest's Ubuntu package source, seeded from env at init.
	PackageMirror string `json:"package_mirror,omitempty"`
	// PortChange is the last automatic port change, cleared by the next start that keeps its ports.
	PortChange    *PortChange    `json:"port_change,omitempty"`
	UpgradeBackup *UpgradeBackup `json:"upgrade_backup,omitempty"`
	// ServerVersion is the release installed in the guest, empty when not known.
	ServerVersion string `json:"server_version,omitempty"`
	// PrivateHosts are the only private addresses the VM may reach. Empty unless a user names one.
	PrivateHosts    []PrivateHost `json:"private_hosts,omitempty"`
	PrivateHostsMax int           `json:"private_hosts_max,omitempty"`
	// Proxy never holds credentials; those live in their own 0600 file.
	Proxy     *Proxy     `json:"proxy,omitempty"`
	NoProxy   []string   `json:"no_proxy,omitempty"`
	CompanyCA *CompanyCA `json:"company_ca,omitempty"`
}

// UpgradeBackup records the last guest data backup taken by vm upgrade.
type UpgradeBackup struct {
	Path   string `json:"path"`
	At     string `json:"at"`
	Result string `json:"result"`
	// RestoreStarted means the live data may be swapped, so what runs cannot be kept.
	RestoreStarted bool `json:"restore_started,omitempty"`
}

// UpgradeTimeout is the stored health gate, else env, else the default.
func (s Settings) UpgradeTimeout(env Lookup) (time.Duration, error) {
	raw := strings.TrimSpace(s.UpgradeHealth)
	if raw == "" {
		raw, _ = env(EnvUpgradeHealth)
		raw = strings.TrimSpace(raw)
	}
	if raw == "" {
		return DefaultUpgradeHealth, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration such as 5m, got %q", EnvUpgradeHealth, raw)
	}
	return d, nil
}

// ListErrorLimit is the stored count, else env, else the default; never below one.
func (s Settings) ListErrorLimit(env Lookup) int {
	if s.WatchListErrors > 0 {
		return s.WatchListErrors
	}
	if n, err := IntEnv(env, EnvWatchListErrors, DefaultWatchListErrors); err == nil && n > 0 {
		return n
	}
	return DefaultWatchListErrors
}

// SocketPathMax reads the unix socket path limit used to choose the Lima home.
func SocketPathMax(env Lookup) (int, error) {
	n, err := IntEnv(env, EnvSocketPathMax, DefaultSocketPathMax)
	if err != nil || n == 0 {
		return DefaultSocketPathMax, err
	}
	return n, nil
}

// Runner is the part of limactl access ReadToken needs.
type Runner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

// ReadToken returns the guest desktop token. It is held in memory only and never logged.
func ReadToken(ctx context.Context, r Runner) (string, error) {
	out, err := r.Run(ctx, "shell", Instance, "--", "sudo", "cat", TokenPath)
	if err != nil {
		return "", errors.New("read the desktop token: the VM is not running or the token is missing")
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return "", errors.New("the desktop token file is empty")
	}
	return tok, nil
}

// TokenExists reports whether the guest token file is present.
func TokenExists(ctx context.Context, r Runner) bool {
	_, err := r.Run(ctx, "shell", Instance, "--", "sudo", "test", "-f", TokenPath)
	return err == nil
}

// ErrNoAccount means the server has no admin yet, so there is nobody to sign in as.
var ErrNoAccount = errors.New("no account exists yet")

// Exchange trades the token for a dashboard session on the loopback port. The Host header is
// the desktop name, which is all the control plane serves.
func Exchange(ctx context.Context, client *http.Client, port int, token string) (*http.Cookie, string, error) {
	p := strconv.Itoa(port)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:"+p+ExchangePath, nil)
	if err != nil {
		return nil, "", err
	}
	req.Host = DashboardHost + ":" + p
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("exchange: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusConflict {
		return nil, "", ErrNoAccount
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("exchange refused: HTTP %d", resp.StatusCode)
	}
	var body struct {
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxExchangeReplyBytes)).Decode(&body); err != nil {
		return nil, "", fmt.Errorf("exchange reply: %w", err)
	}
	for _, c := range resp.Cookies() {
		if c.Name == SessionCookie || c.Name == "__Host-"+SessionCookie {
			return c, body.ExpiresAt, nil
		}
	}
	return nil, "", errors.New("exchange reply carried no session cookie")
}

// Lookup reads one env value, like os.LookupEnv.
type Lookup func(string) (string, bool)

// maxExchangeReplyBytes bounds the loopback sign in reply, which holds one timestamp.
const maxExchangeReplyBytes = 64 << 10

// SeedFromEnv builds first-init settings from env over the ADR defaults.
// Ports stay 0 when unset: the caller picks free ones.
func SeedFromEnv(env Lookup) (Settings, error) {
	d := lima.DefaultSettings()
	s := Settings{Version: SchemaVersion, MemoryMiB: d.MemoryMiB, CPUs: d.CPUs, DiskGiB: d.DiskGiB, SharesMax: lima.DefaultSharesMax}
	for _, f := range []struct {
		name string
		dst  *int
	}{
		{EnvMemoryMiB, &s.MemoryMiB}, {EnvCPUs, &s.CPUs}, {EnvDiskGiB, &s.DiskGiB},
		{EnvDashboardPort, &s.DashboardPort}, {EnvIngressPort, &s.IngressPort},
		{EnvSharesMax, &s.SharesMax},
	} {
		v, err := IntEnv(env, f.name, *f.dst)
		if err != nil {
			return s, err
		}
		*f.dst = v
	}
	on, err := onOffEnv(env, EnvDockerSocket)
	if err != nil {
		return s, err
	}
	s.DockerSocket = on
	if s.RecheckSec, err = IntEnv(env, EnvRecheckSec, guest.DefaultRecheckSec); err != nil {
		return s, err
	}
	if s.RecheckSec < guest.MinRecheckSec || s.RecheckSec > guest.MaxRecheckSec {
		return s, fmt.Errorf("%s must be %d to %d seconds", EnvRecheckSec, guest.MinRecheckSec, guest.MaxRecheckSec)
	}
	if s.WatchListErrors, err = IntEnv(env, EnvWatchListErrors, DefaultWatchListErrors); err != nil {
		return s, err
	}
	if s.WatchListErrors < 1 {
		return s, fmt.Errorf("%s must be at least 1", EnvWatchListErrors)
	}
	raw, _ := env(EnvUpgradeHealth)
	if raw = strings.TrimSpace(raw); raw != "" {
		if _, err := s.UpgradeTimeout(env); err != nil {
			return s, err
		}
		s.UpgradeHealth = raw
	} else {
		s.UpgradeHealth = DefaultUpgradeHealth.String()
	}
	if err := s.seedBoot(env); err != nil {
		return s, err
	}
	if err := s.seedNetwork(env); err != nil {
		return s, err
	}
	if v, _ := env(EnvPackageMirror); strings.TrimSpace(v) != "" {
		s.PackageMirror = strings.TrimSpace(v)
		if err := guest.CheckPackageMirror(s.PackageMirror); err != nil {
			return s, fmt.Errorf("%s: %w", EnvPackageMirror, err)
		}
	}
	return s, nil
}

func onOffEnv(env Lookup, name string) (bool, error) {
	raw, _ := env(name)
	if strings.TrimSpace(raw) == "" {
		return false, nil
	}
	on, err := ParseOnOff(raw)
	if err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	return on, nil
}

// ParseOnOff accepts exactly on or off.
func ParseOnOff(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("want on or off, got %q", v)
}

// RecheckInterval is the stored seconds between isolation rechecks, or the default.
func (s Settings) RecheckInterval() int {
	if s.RecheckSec > 0 {
		return s.RecheckSec
	}
	return guest.DefaultRecheckSec
}

// IntEnv returns the integer in name, or def when unset or empty.
func IntEnv(env Lookup, name string, def int) (int, error) {
	raw, ok := env(name)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer, got %q", name, raw)
	}
	return n, nil
}

// BootTimeout reads APP_VM_BOOT_TIMEOUT as a Go duration.
func BootTimeout(env Lookup) (time.Duration, error) {
	raw, _ := env(EnvBootTimeout)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultBootTimeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration such as 180s, got %q", EnvBootTimeout, raw)
	}
	return d, nil
}

// Limits derives lima limits from the host and APP_VM_MEMORY_* env.
func Limits(env Lookup, hostMemMiB, hostCPUs int, homeDir, dataDir string) (lima.Limits, error) {
	pct, err := IntEnv(env, EnvMemoryMaxPct, lima.DefaultMemoryMaxPercent)
	if err != nil {
		return lima.Limits{}, err
	}
	l := lima.DefaultLimits(hostMemMiB, hostCPUs, pct, homeDir, dataDir)
	minMiB, err := IntEnv(env, EnvMemoryMinMiB, lima.DefaultMemoryMinMiB)
	if err != nil {
		return l, err
	}
	l.MemoryMinMiB = minMiB
	if l.SharesMax, err = IntEnv(env, EnvSharesMax, lima.DefaultSharesMax); err != nil {
		return l, err
	}
	return l, nil
}

// ToLima converts to template settings. Sidecar is supplied by the caller.
func (s Settings) ToLima() lima.Settings {
	l := lima.DefaultSettings()
	l.MemoryMiB, l.CPUs, l.DiskGiB = s.MemoryMiB, s.CPUs, s.DiskGiB
	l.DashboardPort, l.IngressPort = s.DashboardPort, s.IngressPort
	l.SharesMax = s.SharesMax
	for _, sh := range s.Shares {
		l.Shares = append(l.Shares, lima.Share{HostPath: sh.HostPath, GuestPath: sh.GuestPath})
	}
	// The upgrade path renders the check script from here, without Render.
	l.Guest.ExpectedShares = len(l.Shares)
	l.Guest.PackageMirror = s.PackageMirror
	l.Guest.DockerSocket, l.Guest.RecheckSec = s.DockerSocket, s.RecheckInterval()
	l.Guest.Network = guest.Network{Allowed: s.AllowedPairs(), NoProxy: s.guestNoProxy()}
	return l
}

// Validate checks the settings through the template validator.
func (s Settings) Validate(l lima.Limits) error {
	if err := s.validateNetwork(); err != nil {
		return err
	}
	return s.ToLima().Validate(l)
}

// Pending lists settings whose stored value differs from the running one.
func (s Settings) Pending() []string {
	if s.Applied == nil {
		return nil
	}
	var out []string
	add := func(name string, a, b int) {
		if a != b {
			out = append(out, name)
		}
	}
	add("memory", s.MemoryMiB, s.Applied.MemoryMiB)
	add("cpus", s.CPUs, s.Applied.CPUs)
	add("disk", s.DiskGiB, s.Applied.DiskGiB)
	add("dashboard-port", s.DashboardPort, s.Applied.DashboardPort)
	add("ingress-port", s.IngressPort, s.Applied.IngressPort)
	if !slices.Equal(s.Shares, s.Applied.Shares) {
		out = append(out, "shares")
	}
	if s.DockerSocket != s.Applied.DockerSocket {
		out = append(out, "docker-socket")
	} else if s.DockerSocket && s.RecheckInterval() != s.Applied.RecheckSec {
		out = append(out, "isolation-recheck")
	}
	return append(out, s.pendingNetwork()...)
}

// DefaultPath is the settings file under the user config dir.
func DefaultPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Levelrail", "vm", "settings.json"), nil
}

// ErrNotFound means no settings file exists yet.
var ErrNotFound = errors.New("vm settings file not found")

// Load reads and checks the schema version of the file at path.
func Load(path string) (Settings, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path is the per-user settings file
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, ErrNotFound
	}
	if err != nil {
		return Settings{}, err
	}
	var s Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		return Settings{}, fmt.Errorf("vm settings %s: %w", path, err)
	}
	if s.Version != SchemaVersion {
		return Settings{}, fmt.Errorf("vm settings %s: unsupported version %d (want %d)", path, s.Version, SchemaVersion)
	}
	return s, nil
}

// Save writes s atomically with mode 0600: temp file, fsync, rename.
func Save(path string, s Settings) error {
	s.Version = SchemaVersion
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// EnvPackageMirror seeds Settings.PackageMirror.
const EnvPackageMirror = "APP_VM_PACKAGE_MIRROR"

// PortChange records that a taken port was replaced.
type PortChange struct {
	FromDashboard int    `json:"from_dashboard"`
	ToDashboard   int    `json:"to_dashboard"`
	FromIngress   int    `json:"from_ingress"`
	ToIngress     int    `json:"to_ingress"`
	At            string `json:"at"`
}

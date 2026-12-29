package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/nas/synology"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// NASSNMPStore holds per host SNMPv3 settings. Passwords are kept in internal/secrets.
type NASSNMPStore interface {
	SaveNASSNMPHost(ctx context.Context, h store.NASSNMPHost) error
	GetNASSNMPHost(ctx context.Context, host string) (store.NASSNMPHost, error)
	ListNASSNMPHosts(ctx context.Context) ([]store.NASSNMPHost, error)
	DeleteNASSNMPHost(ctx context.Context, host string) error
	AddNASHealthSample(ctx context.Context, s store.NASHealthSample) error
	ListNASHealthSamples(ctx context.Context, host string, limit int) ([]store.NASHealthSample, error)
	PruneNASHealthSamples(ctx context.Context, before string) error
	GetNASHealthState(ctx context.Context, host string) (store.NASHealthState, error)
	SaveNASHealthState(ctx context.Context, host string, s store.NASHealthState) error
}

type nasSNMPSecrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteAll(ctx context.Context, serviceName string) error
}

const (
	nasAuthPasswordKey = "auth_password" //nolint:gosec // an envKey name, not a credential value
	nasPrivPasswordKey = "priv_password" //nolint:gosec // an envKey name, not a credential value

	maxNASTimeoutSeconds = 30
	maxNASRetries        = 5
)

var nasHostRe = lazyre.New(`^[a-z0-9]([a-z0-9._-]{0,251}[a-z0-9])?$`)

// effectiveNASSettings fills a host's zero settings from the live server defaults.
func (rt *Router) effectiveNASSettings(ctx context.Context, h store.NASSNMPHost) store.NASSNMPHost {
	env := func(key string, def int) int {
		if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
			return v
		}
		return def
	}
	pick := func(v *int, def int) {
		if *v == 0 {
			*v = def
		}
	}
	setting := func(key string) int { return rt.runtimeSettings.Int(ctx, key) }
	pick(&h.TimeoutSeconds, env("APP_NAS_SNMP_TIMEOUT_SECONDS", 5))
	pick(&h.Retries, env("APP_NAS_SNMP_RETRIES", 1))
	pick(&h.DiskTempWarnC, setting(runtimesettings.KeyNASDiskHeatWarnC))
	pick(&h.DiskTempCritC, setting(runtimesettings.KeyNASDiskHeatCritC))
	pick(&h.VolumeWarnPercent, setting(runtimesettings.KeyNASVolumeWarnPercent))
	pick(&h.VolumeCritPercent, setting(runtimesettings.KeyNASVolumeCritPercent))
	return h
}

// nasSNMPSettings is the part of a host's configuration that is safe to return.
type nasSNMPSettings struct {
	Host              string `json:"host"`
	Port              int    `json:"port,omitempty"`
	Username          string `json:"username"`
	AuthProtocol      string `json:"auth_protocol"`
	PrivProtocol      string `json:"priv_protocol"`
	TimeoutSeconds    int    `json:"timeout_seconds,omitempty"`
	Retries           int    `json:"retries,omitempty"`
	DiskTempWarnC     int    `json:"disk_temp_warn_c,omitempty"`
	DiskTempCritC     int    `json:"disk_temp_crit_c,omitempty"`
	VolumeWarnPercent int    `json:"volume_warn_percent,omitempty"`
	VolumeCritPercent int    `json:"volume_crit_percent,omitempty"`
}

type nasSNMPRequest struct {
	nasSNMPSettings
	// Write only; blank on update keeps the stored value.
	AuthPassword string `json:"auth_password,omitempty"`
	PrivPassword string `json:"priv_password,omitempty"`
}

type nasSNMPListResponse struct {
	Hosts []nasSNMPSettings `json:"hosts"`
}

type nasHealthResponse struct {
	Host      string `json:"host"`
	Reachable bool   `json:"reachable"`
	Message   string `json:"message,omitempty"`
	CheckedAt string `json:"checked_at"`
	synology.Report
}

func (rt *Router) toNASSettings(ctx context.Context, h store.NASSNMPHost) nasSNMPSettings {
	h = rt.effectiveNASSettings(ctx, h)
	return nasSNMPSettings{
		Host: h.Host, Port: h.Port, Username: h.Username, AuthProtocol: h.AuthProtocol, PrivProtocol: h.PrivProtocol,
		TimeoutSeconds: h.TimeoutSeconds, Retries: h.Retries, DiskTempWarnC: h.DiskTempWarnC, DiskTempCritC: h.DiskTempCritC,
		VolumeWarnPercent: h.VolumeWarnPercent, VolumeCritPercent: h.VolumeCritPercent,
	}
}

func normalizeNASHost(raw string) (string, error) {
	host := strings.ToLower(strings.TrimSpace(raw))
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
			return "", errors.New("host address is not allowed")
		}
		return ip.String(), nil
	}
	if !nasHostRe.MatchString(host) {
		return "", errors.New("host must be an IP address or a host name")
	}
	return host, nil
}

func validateNASSNMPRanges(s nasSNMPSettings) error {
	in := func(v, limit int) bool { return v >= 0 && v <= limit }
	switch {
	case !in(s.Port, 65535):
		return errors.New("port must be between 1 and 65535")
	case !in(s.TimeoutSeconds, maxNASTimeoutSeconds):
		return errors.New("timeout_seconds must be at most 30")
	case !in(s.Retries, maxNASRetries):
		return errors.New("retries must be at most 5")
	case !in(s.DiskTempWarnC, 120) || !in(s.DiskTempCritC, 120):
		return errors.New("disk temperature thresholds must be between 0 and 120")
	case !in(s.VolumeWarnPercent, 100) || !in(s.VolumeCritPercent, 100):
		return errors.New("volume thresholds must be between 0 and 100")
	}
	return nil
}

func (rt *Router) nasSecrets() (nasSNMPSecrets, bool) {
	s, ok := rt.networkShareSecrets.(nasSNMPSecrets)
	return s, ok
}

// handleListNASSNMP handles GET /api/v1/nas/snmp.
func (rt *Router) handleListNASSNMP(w http.ResponseWriter, r *http.Request) {
	hosts, err := rt.nasSNMP.ListNASSNMPHosts(r.Context())
	if err != nil {
		rt.internalError(w, "api: list nas snmp hosts failed", err)
		return
	}
	out := nasSNMPListResponse{Hosts: make([]nasSNMPSettings, 0, len(hosts))}
	for _, h := range hosts {
		out.Hosts = append(out.Hosts, rt.toNASSettings(r.Context(), h))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSaveNASSNMP handles PUT /api/v1/nas/snmp: create or replace one host's monitoring.
func (rt *Router) handleSaveNASSNMP(w http.ResponseWriter, r *http.Request) {
	var req nasSNMPRequest
	if !decodeReq(w, r, &req) {
		return
	}
	sec, ok := rt.nasSecrets()
	if !ok {
		writeError(w, http.StatusNotImplemented, "NAS monitoring is not configured on this control plane (no master key set)")
		return
	}
	host, err := normalizeNASHost(req.Host)
	if err == nil {
		err = validateNASSNMPRanges(req.nasSNMPSettings)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	existing, err := rt.nasSNMP.GetNASSNMPHost(r.Context(), host)
	found := err == nil
	if err != nil && !errors.Is(err, store.ErrNASSNMPHostNotFound) {
		rt.internalError(w, "api: save nas snmp: load existing failed", err, slog.String("host", host))
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	row := store.NASSNMPHost{
		Host: host, Port: req.Port, Username: strings.TrimSpace(req.Username),
		AuthProtocol: strings.ToLower(req.AuthProtocol), PrivProtocol: strings.ToLower(req.PrivProtocol),
		TimeoutSeconds: req.TimeoutSeconds, Retries: req.Retries, DiskTempWarnC: req.DiskTempWarnC, DiskTempCritC: req.DiskTempCritC,
		VolumeWarnPercent: req.VolumeWarnPercent, VolumeCritPercent: req.VolumeCritPercent, CreatedAt: now, UpdatedAt: now,
	}
	if row.Port == 0 {
		row.Port = synology.DefaultPort
	}
	if found {
		row.CreatedAt = existing.CreatedAt
	}

	// Stored passwords stand in for blank ones only so the whole configuration can be validated.
	auth, priv := req.AuthPassword, req.PrivPassword
	if found {
		if auth == "" {
			auth, err = sec.Resolve(r.Context(), store.NASSNMPSecretsKey(host), nasAuthPasswordKey)
		}
		if err == nil && priv == "" {
			priv, err = sec.Resolve(r.Context(), store.NASSNMPSecretsKey(host), nasPrivPasswordKey)
		}
		if err != nil {
			rt.internalError(w, "api: save nas snmp: read stored password failed", err, slog.String("host", host))
			return
		}
	}
	cfg := nasConfig(rt.effectiveNASSettings(r.Context(), row), auth, priv)
	if err := cfg.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	for key, value := range map[string]string{nasAuthPasswordKey: req.AuthPassword, nasPrivPasswordKey: req.PrivPassword} {
		if value == "" {
			continue
		}
		if err := sec.SetValue(r.Context(), store.NASSNMPSecretsKey(host), key, value); err != nil {
			rt.internalError(w, "api: save nas snmp: store password failed", err, slog.String("host", host))
			return
		}
	}
	if err := rt.nasSNMP.SaveNASSNMPHost(r.Context(), row); err != nil {
		rt.internalError(w, "api: save nas snmp failed", err, slog.String("host", host))
		return
	}
	writeJSON(w, http.StatusOK, rt.toNASSettings(r.Context(), row))
}

// handleDeleteNASSNMP handles DELETE /api/v1/nas/snmp?host=.
func (rt *Router) handleDeleteNASSNMP(w http.ResponseWriter, r *http.Request) {
	host, err := normalizeNASHost(r.URL.Query().Get("host"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, err = rt.nasSNMP.GetNASSNMPHost(r.Context(), host)
	if err != nil {
		if errors.Is(err, store.ErrNASSNMPHostNotFound) {
			writeError(w, http.StatusNotFound, "no SNMP monitoring for this host")
			return
		}
		rt.internalError(w, "api: delete nas snmp failed", err, slog.String("host", host))
		return
	}
	if sec, ok := rt.nasSecrets(); ok {
		if err := sec.DeleteAll(r.Context(), store.NASSNMPSecretsKey(host)); err != nil {
			rt.internalError(w, "api: delete nas snmp: remove passwords failed", err, slog.String("host", host))
			return
		}
	}
	// The row goes last so a failed secret delete can be retried.
	if err := rt.nasSNMP.DeleteNASSNMPHost(r.Context(), host); err != nil {
		rt.internalError(w, "api: delete nas snmp failed", err, slog.String("host", host))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func nasConfig(h store.NASSNMPHost, auth, priv string) synology.Config {
	return synology.Config{
		Host: h.Host, Port: uint16(h.Port), //nolint:gosec // range checked on save
		Username: h.Username, AuthProtocol: h.AuthProtocol, AuthPassword: auth, PrivProtocol: h.PrivProtocol, PrivPassword: priv,
		Timeout: time.Duration(h.TimeoutSeconds) * time.Second, Retries: h.Retries,
	}
}

// handleNASHealth handles GET /api/v1/nas/snmp/health?host=: one live read, nothing stored.
func (rt *Router) handleNASHealth(w http.ResponseWriter, r *http.Request) {
	host, err := normalizeNASHost(r.URL.Query().Get("host"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	row, err := rt.nasSNMP.GetNASSNMPHost(r.Context(), host)
	if errors.Is(err, store.ErrNASSNMPHostNotFound) {
		writeError(w, http.StatusNotFound, "no SNMP monitoring for this host")
		return
	}
	if err != nil {
		rt.internalError(w, "api: nas health: load host failed", err, slog.String("host", host))
		return
	}
	sec, ok := rt.nasSecrets()
	if !ok {
		writeError(w, http.StatusNotImplemented, "NAS monitoring is not configured on this control plane (no master key set)")
		return
	}
	out, err := rt.readNASHealth(r.Context(), sec, row)
	if err != nil {
		rt.internalError(w, "api: nas health: read stored password failed", err, slog.String("host", host))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// readNASHealth reads one NAS now. An unreachable NAS is an unknown report; only a secret failure errors.
func (rt *Router) readNASHealth(ctx context.Context, sec nasSNMPSecrets, row store.NASSNMPHost) (nasHealthResponse, error) {
	host := row.Host
	auth, err := sec.Resolve(ctx, store.NASSNMPSecretsKey(host), nasAuthPasswordKey)
	var priv string
	if err == nil {
		priv, err = sec.Resolve(ctx, store.NASSNMPSecretsKey(host), nasPrivPasswordKey)
	}
	if err != nil {
		return nasHealthResponse{}, fmt.Errorf("resolve nas passwords: %w", err)
	}

	eff := rt.effectiveNASSettings(ctx, row)
	cfg := nasConfig(eff, auth, priv)
	// Three requests per read (system, disks, volumes), each with its retries.
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout*time.Duration(3*(cfg.Retries+1)))
	defer cancel()
	dial := rt.nasDial
	if dial == nil {
		dial = synology.Dial
	}
	report, err := synology.Read(ctx, dial, cfg, synology.Thresholds{
		DiskTempWarnC: eff.DiskTempWarnC, DiskTempCritC: eff.DiskTempCritC,
		VolumeWarnPercent: eff.VolumeWarnPercent, VolumeCritPercent: eff.VolumeCritPercent,
	})
	out := nasHealthResponse{Host: host, Reachable: err == nil, CheckedAt: time.Now().UTC().Format(time.RFC3339), Report: report}
	if err != nil {
		rt.logger.Warn("api: nas health: read failed", slog.String("host", host), slog.String("error", err.Error()))
		out.Message = "No SNMP answer. Check that SNMPv3 is on, UDP " + strconv.Itoa(row.Port) + " is reachable, and the user, protocols and passwords match."
		out.Report = synology.Report{Status: synology.LevelUnknown, Problems: []string{}, Disks: []synology.Disk{}, Volumes: []synology.Volume{}, System: synology.System{Status: synology.LevelUnknown}}
	}
	return out, nil
}

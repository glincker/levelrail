package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/snmp"
	"github.com/glincker/levelrail/internal/store"
)

const (
	snmpTimeout   = 5 * time.Second
	snmpSecretKey = "snmp_secret" //nolint:gosec // an envKey name, not a credential value
	snmpPrivKey   = "snmp_priv"   //nolint:gosec // an envKey name, not a credential value
)

// NetworkDeviceSNMPStore keeps the non-secret SNMP settings of devices.
type NetworkDeviceSNMPStore interface {
	SaveNetworkDeviceSNMP(ctx context.Context, c store.NetworkDeviceSNMP) error
	GetNetworkDeviceSNMP(ctx context.Context, deviceID string) (store.NetworkDeviceSNMP, error)
	DeleteNetworkDeviceSNMP(ctx context.Context, deviceID string) error
}

func snmpSecretsName(deviceID string) string { return "netdevice-snmp:" + deviceID }

type snmpSettingsRequest struct {
	Version      string `json:"version"`
	Port         int    `json:"port,omitempty"`
	Username     string `json:"username,omitempty"`
	AuthProtocol string `json:"auth_protocol,omitempty"`
	PrivProtocol string `json:"priv_protocol,omitempty"`
	// Secret is the v2c community or the v3 auth password. Never returned.
	Secret     string `json:"secret,omitempty"`
	PrivSecret string `json:"priv_secret,omitempty"`
}

type snmpInterfaceResource struct {
	Name     string `json:"name"`
	Up       bool   `json:"up"`
	InBytes  int64  `json:"in_bytes"`
	OutBytes int64  `json:"out_bytes"`
}

type snmpSupplyResource struct {
	Name    string `json:"name"`
	Percent int    `json:"percent"`
	Warn    bool   `json:"warn"`
}

type snmpTempResource struct {
	Celsius int  `json:"celsius"`
	Warn    bool `json:"warn"`
}

type snmpReportResource struct {
	Configured    bool                    `json:"configured"`
	Error         string                  `json:"error,omitempty"`
	Name          string                  `json:"name,omitempty"`
	UptimeSeconds int64                   `json:"uptime_seconds"`
	Interfaces    []snmpInterfaceResource `json:"interfaces"`
	Supplies      []snmpSupplyResource    `json:"supplies"`
	Temperatures  []snmpTempResource      `json:"temperatures"`
}

func (rt *Router) registerNetworkDeviceSNMPRoutes(mux *http.ServeMux) {
	// Reads uptime, interfaces, supplies and temperatures from a device over SNMP.
	mux.HandleFunc("GET /api/v1/network-devices/{id}/snmp", rt.requireAbility(AbilityRead, rt.handleReadDeviceSNMP))
	// Saves a device's SNMP settings; secrets are write only.
	mux.HandleFunc("PUT /api/v1/network-devices/{id}/snmp", rt.requireAbility(AbilityRoot, rt.handleSaveDeviceSNMP))
	// Removes a device's SNMP settings and secrets.
	mux.HandleFunc("DELETE /api/v1/network-devices/{id}/snmp", rt.requireAbility(AbilityRoot, rt.handleDeleteDeviceSNMP))
}

func snmpHost(address string) string {
	if h, _, err := net.SplitHostPort(address); err == nil {
		return h
	}
	return address
}

func (rt *Router) handleSaveDeviceSNMP(w http.ResponseWriter, r *http.Request) {
	sec, ok := rt.nasSecrets()
	if !ok || rt.deviceSNMP == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane")
		return
	}
	d, err := rt.networkDevices.GetNetworkDevice(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.writeNetworkDeviceError(w, "api: snmp: load device failed", err)
		return
	}
	req, ok := decodeJSON[snmpSettingsRequest](w, r, 4<<10)
	if !ok {
		return
	}
	// Both secrets are required on every save, so a changed version never mixes old and new ones.
	cfg := snmp.Config{Host: snmpHost(d.Address), Version: req.Version, Port: req.Port, Username: req.Username,
		AuthProtocol: req.AuthProtocol, PrivProtocol: req.PrivProtocol, Secret: req.Secret, PrivSecret: req.PrivSecret}
	if err := cfg.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := snmpSecretsName(d.ID)
	if err := sec.SetValue(r.Context(), name, snmpSecretKey, req.Secret); err != nil {
		rt.internalError(w, "api: snmp: store secret failed", err)
		return
	}
	if req.PrivSecret != "" {
		if err := sec.SetValue(r.Context(), name, snmpPrivKey, req.PrivSecret); err != nil {
			rt.internalError(w, "api: snmp: store secret failed", err)
			return
		}
	}
	if err := rt.deviceSNMP.SaveNetworkDeviceSNMP(r.Context(), store.NetworkDeviceSNMP{DeviceID: d.ID, Version: req.Version,
		Port: req.Port, Username: req.Username, AuthProtocol: req.AuthProtocol, PrivProtocol: req.PrivProtocol}); err != nil {
		rt.internalError(w, "api: snmp: save failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) removeDeviceSNMP(ctx context.Context, id string) error {
	if rt.deviceSNMP == nil {
		return nil
	}
	if err := rt.deviceSNMP.DeleteNetworkDeviceSNMP(ctx, id); err != nil {
		return err
	}
	if sec, ok := rt.nasSecrets(); ok {
		return sec.DeleteAll(ctx, snmpSecretsName(id))
	}
	return nil
}

func (rt *Router) handleDeleteDeviceSNMP(w http.ResponseWriter, r *http.Request) {
	if err := rt.removeDeviceSNMP(r.Context(), r.PathValue("id")); err != nil {
		rt.internalError(w, "api: snmp: delete failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) handleReadDeviceSNMP(w http.ResponseWriter, r *http.Request) {
	res := snmpReportResource{Interfaces: []snmpInterfaceResource{}, Supplies: []snmpSupplyResource{}, Temperatures: []snmpTempResource{}}
	sec, ok := rt.nasSecrets()
	if !ok || rt.deviceSNMP == nil {
		writeJSON(w, http.StatusOK, res)
		return
	}
	ctx := r.Context()
	d, err := rt.networkDevices.GetNetworkDevice(ctx, r.PathValue("id"))
	if err != nil {
		rt.writeNetworkDeviceError(w, "api: snmp: load device failed", err)
		return
	}
	c, err := rt.deviceSNMP.GetNetworkDeviceSNMP(ctx, d.ID)
	if errors.Is(err, store.ErrNetworkDeviceSNMPNotFound) {
		writeJSON(w, http.StatusOK, res)
		return
	}
	if err != nil {
		rt.internalError(w, "api: snmp: load settings failed", err)
		return
	}
	res.Configured = true
	cfg := snmp.Config{Host: snmpHost(d.Address), Version: c.Version, Port: c.Port, Username: c.Username,
		AuthProtocol: c.AuthProtocol, PrivProtocol: c.PrivProtocol, Timeout: snmpTimeout}
	cfg.Secret, err = sec.Resolve(ctx, snmpSecretsName(d.ID), snmpSecretKey)
	if err == nil && c.Version == snmp.V3 {
		cfg.PrivSecret, err = sec.Resolve(ctx, snmpSecretsName(d.ID), snmpPrivKey)
	}
	if err != nil {
		rt.internalError(w, "api: snmp: resolve secret failed", err)
		return
	}
	report, err := readSNMP(ctx, cfg)
	if err != nil {
		rt.logger.Warn("api: snmp: read failed", slog.String("device_id", d.ID), slog.String("error", err.Error()))
		res.Error = "the device did not answer, check the address and the community or passwords"
		writeJSON(w, http.StatusOK, res)
		return
	}
	res.Name, res.UptimeSeconds = report.Name, report.UptimeSeconds
	for _, i := range report.Interfaces {
		res.Interfaces = append(res.Interfaces, snmpInterfaceResource{Name: i.Name, Up: i.Up, InBytes: i.InBytes, OutBytes: i.OutBytes})
	}
	supplyWarn := rt.hostIOThreshold(ctx, runtimesettings.KeySNMPSupplyWarnPercent)
	for _, s := range report.Supplies {
		res.Supplies = append(res.Supplies, snmpSupplyResource{Name: s.Name, Percent: s.Percent, Warn: s.Percent >= 0 && int64(s.Percent) <= int64(supplyWarn)})
	}
	tempWarn := rt.hostIOThreshold(ctx, runtimesettings.KeySNMPTempWarnCelsius)
	for _, c := range report.TempsCelsius {
		res.Temperatures = append(res.Temperatures, snmpTempResource{Celsius: c, Warn: tempWarn > 0 && int64(c) >= int64(tempWarn)})
	}
	writeJSON(w, http.StatusOK, res)
}

func readSNMP(ctx context.Context, cfg snmp.Config) (snmp.Report, error) {
	s, err := snmp.Dial(ctx, cfg)
	if err != nil {
		return snmp.Report{}, err
	}
	defer func() { _ = s.Close() }()
	return snmp.Read(s)
}

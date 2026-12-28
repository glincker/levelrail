package api

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/snmp"
	"github.com/glincker/levelrail/internal/store"
)

const (
	kindDeviceSupply = "network_device_supply"
	kindDeviceTemp   = "network_device_temp"
	// snmpSamplingIdle is how often a switched off schedule is looked at again.
	snmpSamplingIdle = time.Minute * 5
)

type snmpSampleStore interface {
	AddNetworkDeviceSNMPSample(ctx context.Context, deviceID string, s store.NetworkDeviceSNMPSample, keep int) error
	ListNetworkDeviceSNMPSamples(ctx context.Context, deviceID string, limit int) ([]store.NetworkDeviceSNMPSample, error)
}

type snmpSampleResource struct {
	At            string `json:"at"`
	SupplyPercent int    `json:"supply_percent"`
	TempCelsius   int    `json:"temp_celsius"`
}

// snmpDeviceConfig is the connection of one device with its secrets resolved.
func (rt *Router) snmpDeviceConfig(ctx context.Context, sec nasSNMPSecrets, d store.NetworkDevice, c store.NetworkDeviceSNMP) (snmp.Config, error) {
	// ref: 3e73aacc7db4
	cfg := snmp.Config{Host: snmpHost(d.Address), Version: c.Version, Port: c.Port, Username: c.Username,
		AuthProtocol: c.AuthProtocol, PrivProtocol: c.PrivProtocol, Timeout: snmpTimeout}
	var err error
	cfg.Secret, err = sec.Resolve(ctx, snmpSecretsName(d.ID), snmpSecretKey)
	if err == nil && c.Version == snmp.V3 {
		cfg.PrivSecret, err = sec.Resolve(ctx, snmpSecretsName(d.ID), snmpPrivKey)
	}
	return cfg, err
}

func worstSNMPSample(r snmp.Report, at time.Time) store.NetworkDeviceSNMPSample {
	s := store.NetworkDeviceSNMPSample{At: at.UTC().Format(time.RFC3339), SupplyPercent: -1, TempCelsius: -1}
	for _, sup := range r.Supplies {
		if sup.Percent >= 0 && (s.SupplyPercent < 0 || sup.Percent < s.SupplyPercent) {
			s.SupplyPercent = sup.Percent
		}
	}
	for _, c := range r.TempsCelsius {
		s.TempCelsius = max(s.TempCelsius, c)
	}
	return s
}

func (rt *Router) sampleSNMPDevices(ctx context.Context) {
	sec, ok := rt.nasSecrets()
	st, has := rt.deviceSNMP.(snmpSampleStore)
	if !ok || !has || rt.networkDevices == nil {
		return
	}
	devices, err := rt.networkDevices.ListNetworkDevices(ctx)
	if err != nil {
		rt.logger.Warn("api: snmp sampling: list devices failed", slog.String("error", err.Error()))
		return
	}
	keep := rt.runtimeSettings.Int(ctx, runtimesettings.KeySNMPHistorySamples)
	for _, d := range devices {
		c, err := rt.deviceSNMP.GetNetworkDeviceSNMP(ctx, d.ID)
		if err != nil {
			continue
		}
		cfg, err := rt.snmpDeviceConfig(ctx, sec, d, c)
		if err != nil {
			rt.logger.Warn("api: snmp sampling: resolve secret failed", slog.String("device_id", d.ID), slog.String("error", err.Error()))
			continue
		}
		report, err := readSNMP(ctx, cfg)
		if err != nil {
			rt.logger.Debug("api: snmp sampling: no answer", slog.String("device_id", d.ID), slog.String("error", err.Error()))
			continue
		}
		if err := st.AddNetworkDeviceSNMPSample(ctx, d.ID, worstSNMPSample(report, time.Now()), keep); err != nil {
			rt.logger.Warn("api: snmp sampling: save failed", slog.String("device_id", d.ID), slog.String("error", err.Error()))
		}
	}
}

// StartSNMPSampling reads every SNMP device on the configured interval until ctx ends; 0 pauses it.
func (rt *Router) StartSNMPSampling(ctx context.Context) {
	go func() {
		for {
			every := rt.runtimeSettings.Duration(ctx, runtimesettings.KeySNMPSampleInterval)
			if every > 0 {
				rt.sampleSNMPDevices(ctx)
			} else {
				every = snmpSamplingIdle
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(every):
			}
		}
	}()
}

func (rt *Router) handleDeviceSNMPHistory(w http.ResponseWriter, r *http.Request) {
	out := []snmpSampleResource{}
	st, ok := rt.deviceSNMP.(snmpSampleStore)
	if !ok {
		writeJSON(w, http.StatusOK, out)
		return
	}
	d, err := rt.networkDevices.GetNetworkDevice(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.writeNetworkDeviceError(w, "api: snmp history: load device failed", err)
		return
	}
	rows, err := st.ListNetworkDeviceSNMPSamples(r.Context(), d.ID, rt.runtimeSettings.Int(r.Context(), runtimesettings.KeySNMPHistorySamples))
	if err != nil {
		rt.internalError(w, "api: snmp history failed", err)
		return
	}
	for _, s := range rows {
		out = append(out, snmpSampleResource(s))
	}
	writeJSON(w, http.StatusOK, out)
}

// deviceSNMPItems warns from the newest reading of one device.
func (rt *Router) deviceSNMPItems(ctx context.Context, d store.NetworkDevice) []attention.Item {
	st, ok := rt.deviceSNMP.(snmpSampleStore)
	if !ok {
		return nil
	}
	rows, err := st.ListNetworkDeviceSNMPSamples(ctx, d.ID, 1)
	if err != nil || len(rows) == 0 {
		return nil
	}
	s := rows[len(rows)-1]
	var items []attention.Item
	add := func(kind, title, detail, action string) {
		it := feedItem(attention.Warning, kind, d.Name, detail, map[string]string{"device": d.ID})
		it.Title, it.Action, it.Link, it.Class = title, action, "/homelab", attention.ClassIncident
		items = append(items, it)
	}
	if warn := rt.hostIOThreshold(ctx, runtimesettings.KeySNMPSupplyWarnPercent); s.SupplyPercent >= 0 && int64(s.SupplyPercent) <= int64(warn) {
		add(kindDeviceSupply, d.Name+" is low on a supply", "Lowest supply is at "+strconv.Itoa(s.SupplyPercent)+"%.", "Replace the toner, ink or drum soon")
	}
	if warn := rt.hostIOThreshold(ctx, runtimesettings.KeySNMPTempWarnCelsius); warn > 0 && int64(s.TempCelsius) >= int64(warn) {
		add(kindDeviceTemp, d.Name+" is running hot", "A sensor reads "+strconv.Itoa(s.TempCelsius)+" degrees Celsius.", "Check the airflow and the room temperature")
	}
	return items
}

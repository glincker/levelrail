package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/nas/synology"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	nasHistoryDefaultLimit = 100
	nasHistoryMaxLimit     = 1000
)

type nasHealthSampleResource struct {
	CheckedAt            string   `json:"checked_at"`
	Reachable            bool     `json:"reachable"`
	Status               string   `json:"status"`
	Problems             []string `json:"problems"`
	MaxDiskTempC         int      `json:"max_disk_temp_c,omitempty"`
	MaxVolumeUsedPercent int      `json:"max_volume_used_percent,omitempty"`
}

type nasHistoryResponse struct {
	Host    string                    `json:"host"`
	Samples []nasHealthSampleResource `json:"samples"`
}

// handleNASHistory handles GET /api/v1/nas/snmp/history?host=&limit=.
func (rt *Router) handleNASHistory(w http.ResponseWriter, r *http.Request) {
	// ref: c41a2a8f1a9c
	host, err := normalizeNASHost(r.URL.Query().Get("host"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit := nasHistoryDefaultLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > nasHistoryMaxLimit {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 1000")
			return
		}
	}
	if _, err := rt.nasSNMP.GetNASSNMPHost(r.Context(), host); err != nil {
		if errors.Is(err, store.ErrNASSNMPHostNotFound) {
			writeError(w, http.StatusNotFound, "no SNMP monitoring for this host")
			return
		}
		rt.internalError(w, "api: nas history: load host failed", err, slog.String("host", host))
		return
	}
	samples, err := rt.nasSNMP.ListNASHealthSamples(r.Context(), host, limit)
	if err != nil {
		rt.internalError(w, "api: nas history failed", err, slog.String("host", host))
		return
	}
	out := nasHistoryResponse{Host: host, Samples: make([]nasHealthSampleResource, 0, len(samples))}
	for _, s := range samples {
		out.Samples = append(out.Samples, nasHealthSampleResource{
			CheckedAt: s.CheckedAt, Reachable: s.Reachable, Status: s.Status, Problems: s.Problems,
			MaxDiskTempC: s.MaxDiskTempC, MaxVolumeUsedPercent: s.MaxVolumeUsedPercent,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// RunNASHealthWatcher polls every monitored NAS until ctx ends and returns at once; the interval is read before each wait.
func (rt *Router) RunNASHealthWatcher(ctx context.Context, notify func(context.Context, string) error) {
	wait := func(ctx context.Context) time.Duration {
		return max(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyNASHealthPollInterval), time.Minute)
	}
	footprint.AfterVar(ctx, 0, wait, func(ctx context.Context) {
		rt.refreshApplianceItems(ctx, time.Now())
		rt.pollNASHealth(ctx, notify)
	})
}

func (rt *Router) pollNASHealth(ctx context.Context, notify func(context.Context, string) error) {
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyNASHealthPollEnabled) {
		return
	}
	sec, ok := rt.nasSecrets()
	if !ok {
		return
	}
	hosts, err := rt.nasSNMP.ListNASSNMPHosts(ctx)
	if err != nil {
		rt.logger.Warn("api: nas watch: list hosts failed", slog.String("error", err.Error()))
		return
	}
	for _, h := range hosts {
		if ctx.Err() != nil {
			return
		}
		if err := rt.pollNASHost(ctx, sec, h, notify); err != nil {
			rt.logger.Warn("api: nas watch failed", slog.String("host", h.Host), slog.String("error", err.Error()))
		}
	}
	keep := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyNASHealthHistoryKeep)
	if keep > 0 {
		if err := rt.nasSNMP.PruneNASHealthSamples(ctx, time.Now().UTC().Add(-keep).Format(time.RFC3339)); err != nil {
			rt.logger.Warn("api: nas watch: prune failed", slog.String("error", err.Error()))
		}
	}
}

func (rt *Router) pollNASHost(ctx context.Context, sec nasSNMPSecrets, h store.NASSNMPHost, notify func(context.Context, string) error) error {
	health, err := rt.readNASHealth(ctx, sec, h)
	if err != nil {
		return err
	}
	// A shutdown mid read says nothing about the NAS.
	if ctx.Err() != nil {
		return nil
	}
	sample := store.NASHealthSample{Host: h.Host, CheckedAt: health.CheckedAt, Reachable: health.Reachable, Status: health.Status, Problems: health.Problems}
	for _, d := range health.Disks {
		sample.MaxDiskTempC = max(sample.MaxDiskTempC, d.TemperatureC)
	}
	for _, v := range health.Volumes {
		sample.MaxVolumeUsedPercent = max(sample.MaxVolumeUsedPercent, v.UsedPercent)
	}
	if err := rt.nasSNMP.AddNASHealthSample(ctx, sample); err != nil {
		return err
	}

	saved, err := rt.nasSNMP.GetNASHealthState(ctx, h.Host)
	if err != nil {
		return err
	}
	confirm := rt.runtimeSettings.Int(ctx, runtimesettings.KeyNASHealthConfirm)
	state, due := synology.AlertState(saved).Advance(synology.AlertKeys(health.Report, health.Reachable), confirm)
	var sendErr error
	if due && notify != nil {
		// An undelivered alert stays pending and is sent again on the next poll.
		if sendErr = notify(ctx, nasNotice(health)); sendErr == nil {
			state = state.Announced()
		}
	}
	if err := rt.nasSNMP.SaveNASHealthState(ctx, h.Host, store.NASHealthState(state)); err != nil {
		return err
	}
	if sendErr != nil {
		return fmt.Errorf("send nas alert: %w", sendErr)
	}
	return nil
}

func nasNotice(h nasHealthResponse) string {
	switch {
	case !h.Reachable:
		return "NAS " + h.Host + " cannot be read over SNMP, so its health is unknown."
	case h.Status == synology.LevelOK:
		return "NAS " + h.Host + " is healthy again."
	}
	return "NAS " + h.Host + ": " + h.Status + "\n" + strings.Join(h.Problems, "\n")
}

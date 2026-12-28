package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/hwhealth"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ticker"
)

// diskHealthTick is how often the worker looks whether a sample or test is due.
const diskHealthTick = 15 * time.Minute

// maxSelfTestBody bounds the self-test request.
const maxSelfTestBody = 1 << 10

type diskHealthStore interface {
	AddDiskReading(ctx context.Context, r store.DiskReading) error
	ListDiskReadings(ctx context.Context, nodeID string, since time.Time) ([]store.DiskReading, error)
	PruneDiskReadings(ctx context.Context, before time.Time) error
	LastDiskSelfTest(ctx context.Context, nodeID, disk, kind string) (time.Time, error)
	SetDiskSelfTest(ctx context.Context, nodeID, disk, kind string, at time.Time) error
}

// Swapped in tests.
var (
	readLocalSMART     = hwhealth.CollectSMART
	startDiskSelfTest  = hwhealth.StartSelfTest
	diskSelfTestResult = hwhealth.SelfTestResult
)

type diskReadingResource struct {
	At          time.Time `json:"at"`
	Passed      *bool     `json:"passed,omitempty"`
	Reallocated *int64    `json:"reallocated,omitempty"`
	Pending     *int64    `json:"pending,omitempty"`
	MediaErrors *int64    `json:"media_errors,omitempty"`
	PercentUsed *int64    `json:"percent_used,omitempty"`
	Celsius     *int64    `json:"celsius,omitempty"`
}

type diskHistoryResource struct {
	Disk     string                `json:"disk"`
	Rising   []string              `json:"rising"`
	SelfTest string                `json:"self_test,omitempty"`
	Readings []diskReadingResource `json:"readings"`
}

type diskHealthResource struct {
	CanTest bool                  `json:"can_test"`
	Disks   []diskHistoryResource `json:"disks"`
}

func (rt *Router) registerDiskHealthRoutes(mux *http.ServeMux) {
	// ref: a09f58620ee2
	// Stored SMART history of one server's disks, with the counters that grew.
	mux.HandleFunc("GET /api/v1/nodes/{id}/disk-health", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeDiskHealth))
	// Start a short or long self-test on a disk of this server.
	mux.HandleFunc("POST /api/v1/nodes/{id}/disk-health/{disk}/self-test", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleStartDiskSelfTest))
}

// risingCounters names the error counters that grew between the oldest and newest reading.
func risingCounters(readings []store.DiskReading, since time.Time) []string {
	out := []string{}
	for _, c := range []struct {
		name string
		get  func(store.DiskReading) *int64
	}{
		{"reallocated", func(r store.DiskReading) *int64 { return r.Reallocated }},
		{"pending", func(r store.DiskReading) *int64 { return r.Pending }},
		{"media_errors", func(r store.DiskReading) *int64 { return r.MediaErrors }},
	} {
		var first, last *int64
		for _, r := range readings {
			if v := c.get(r); v != nil && !r.At.Before(since) {
				if first == nil {
					first = v
				}
				last = v
			}
		}
		if first != nil && *last > *first {
			out = append(out, c.name)
		}
	}
	return out
}

func (rt *Router) diskReadingHistory(ctx context.Context, st diskHealthStore, nodeID string) ([]diskHistoryResource, error) {
	now := time.Now()
	readings, err := st.ListDiskReadings(ctx, nodeID, now.Add(-rt.runtimeSettings.Duration(ctx, runtimesettings.KeyDiskHealthRetention)))
	if err != nil {
		return nil, fmt.Errorf("list disk readings: %w", err)
	}
	since := now.Add(-rt.runtimeSettings.Duration(ctx, runtimesettings.KeyDiskHealthRise))
	out := []diskHistoryResource{}
	for start := 0; start < len(readings); {
		end := start
		for end < len(readings) && readings[end].Disk == readings[start].Disk {
			end++
		}
		group := readings[start:end]
		h := diskHistoryResource{Disk: group[0].Disk, Rising: risingCounters(group, since), Readings: []diskReadingResource{}}
		for _, r := range group {
			h.Readings = append(h.Readings, diskReadingResource{
				At: r.At, Passed: r.Passed, Reallocated: r.Reallocated, Pending: r.Pending,
				MediaErrors: r.MediaErrors, PercentUsed: r.PercentUsed, Celsius: r.Celsius,
			})
		}
		out = append(out, h)
		start = end
	}
	return out, nil
}

func (rt *Router) diskHealthNode(w http.ResponseWriter, r *http.Request) (*store.Node, diskHealthStore, bool) {
	st, ok := rt.nodes.(diskHealthStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "disk health history is not configured on this control plane")
		return nil, nil, false
	}
	id := r.PathValue("id")
	n, err := rt.nodes.GetNode(r.Context(), id)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return nil, nil, false
	} else if err != nil {
		rt.internalError(w, "api: disk health: load node failed", err, slog.String("node_id", id))
		return nil, nil, false
	}
	return n, st, true
}

func (rt *Router) handleGetNodeDiskHealth(w http.ResponseWriter, r *http.Request) {
	n, st, ok := rt.diskHealthNode(w, r)
	if !ok {
		return
	}
	disks, err := rt.diskReadingHistory(r.Context(), st, n.ID)
	if err != nil {
		rt.internalError(w, "api: disk health: history failed", err, slog.String("node_id", n.ID))
		return
	}
	out := diskHealthResource{CanTest: rt.isLocalNodeRecord(n), Disks: disks}
	if out.CanTest {
		for i := range out.Disks {
			out.Disks[i].SelfTest = diskSelfTestResult(r.Context(), out.Disks[i].Disk)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleStartDiskSelfTest(w http.ResponseWriter, r *http.Request) {
	n, st, ok := rt.diskHealthNode(w, r)
	if !ok {
		return
	}
	body, ok := decodeJSON[struct {
		Kind string `json:"kind"`
	}](w, r, maxSelfTestBody)
	if !ok {
		return
	}
	if !rt.isLocalNodeRecord(n) {
		writeError(w, http.StatusConflict, "self-tests can only be started on the control plane server")
		return
	}
	disk := r.PathValue("disk")
	err := startDiskSelfTest(r.Context(), disk, body.Kind)
	switch {
	case errors.Is(err, hwhealth.ErrSelfTestKind):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, hwhealth.ErrUnknownDisk):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		if err := st.SetDiskSelfTest(r.Context(), n.ID, disk, body.Kind, time.Now()); err != nil {
			rt.logger.Warn("api: disk health: record self test failed", slog.String("error", err.Error()))
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"disk": disk, "kind": strings.ToLower(body.Kind), "status": "started"})
	}
}

// RunDiskHealth records SMART history and starts scheduled self-tests until ctx ends.
func (rt *Router) RunDiskHealth(ctx context.Context) {
	st, ok := rt.nodes.(diskHealthStore)
	if !ok {
		return
	}
	var lastSample time.Time
	err := footprint.Every(ctx, "disk health history", ticker.Safe(diskHealthTick, ticker.DefaultInterval), rt.logger, func(ctx context.Context) error {
		if err := rt.scheduleScrubs(ctx, st, time.Now()); err != nil {
			rt.logger.Warn("api: storage pools: schedule failed", slog.String("error", err.Error()))
		}
		every := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyDiskHealthSample)
		if every <= 0 || time.Since(lastSample) < every {
			return nil
		}
		lastSample = time.Now()
		return rt.sampleDiskHealth(ctx, st, lastSample)
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		rt.logger.Error("disk health history stopped", slog.String("error", err.Error()))
	}
}

func (rt *Router) sampleDiskHealth(ctx context.Context, st diskHealthStore, now time.Time) error {
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return fmt.Errorf("list nodes: %w", err)
	}
	for i := range nodes {
		n := &nodes[i]
		var smart hwhealth.SMART
		switch {
		case rt.isLocalNodeRecord(n):
			smart = readLocalSMART(ctx)
		case rt.nodeOnb != nil:
			got, ok := rt.nodeOnb.src.Get(n.ID)
			if !ok || got.Report.Hardware == nil || got.Stale(rt.nodeOnb.now()) {
				continue
			}
			smart = got.Report.Hardware.SMART
		}
		for _, d := range smart.Disks {
			if d.Unavailable != "" {
				continue
			}
			if err := st.AddDiskReading(ctx, store.DiskReading{
				NodeID: n.ID, Disk: d.Name, At: now, Passed: d.Passed, Reallocated: d.Reallocated,
				Pending: d.Pending, MediaErrors: d.MediaErrors, PercentUsed: d.PercentUsed, Celsius: d.Celsius,
			}); err != nil {
				return fmt.Errorf("add disk reading: %w", err)
			}
			if rt.isLocalNodeRecord(n) {
				rt.scheduleSelfTest(ctx, st, n.ID, d.Name, now)
			}
		}
	}
	if keep := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyDiskHealthRetention); keep > 0 {
		if err := st.PruneDiskReadings(ctx, now.Add(-keep)); err != nil {
			return fmt.Errorf("prune disk readings: %w", err)
		}
	}
	return nil
}

// scheduleSelfTest starts at most one due test per disk per pass, the long one first.
func (rt *Router) scheduleSelfTest(ctx context.Context, st diskHealthStore, nodeID, disk string, now time.Time) {
	for _, t := range []struct{ kind, key string }{
		{hwhealth.SelfTestLong, runtimesettings.KeyDiskHealthLongTest},
		{hwhealth.SelfTestShort, runtimesettings.KeyDiskHealthShortTest},
	} {
		every := rt.runtimeSettings.Duration(ctx, t.key)
		if every <= 0 {
			continue
		}
		last, err := st.LastDiskSelfTest(ctx, nodeID, disk, t.kind)
		if err != nil || now.Sub(last) < every {
			continue
		}
		if err := startDiskSelfTest(ctx, disk, t.kind); err != nil {
			rt.logger.Warn("api: disk health: scheduled self test failed", slog.String("disk", disk), slog.String("error", err.Error()))
		}
		// Recorded even on failure, so a disk that refuses is not retried every pass.
		if err := st.SetDiskSelfTest(ctx, nodeID, disk, t.kind, now); err != nil {
			rt.logger.Warn("api: disk health: record self test failed", slog.String("error", err.Error()))
		}
		return
	}
}

func (rt *Router) diskRisingAttentionItems(r *http.Request, abilities []string) []attention.Item {
	st, ok := rt.nodes.(diskHealthStore)
	if !ok || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	nodes, err := rt.nodes.ListNodes(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list nodes failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for i := range nodes {
		disks, err := rt.diskReadingHistory(r.Context(), st, nodes[i].ID)
		if err != nil {
			rt.logger.Warn("api: attention feed: disk history failed", slog.String("error", err.Error()))
			continue
		}
		for _, d := range disks {
			if len(d.Rising) > 0 {
				items = append(items, attention.DiskRisingItem(nodes[i].ID, nodes[i].Name, d.Disk,
					"Growing counters: "+strings.ReplaceAll(strings.Join(d.Rising, ", "), "_", " ")))
			}
		}
	}
	return items
}

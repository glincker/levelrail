package api

import (
	"context"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/store"
)

type hubqRunner struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Health   string `json:"health"`
	Pressure string `json:"pressure"`
	// SlotsUsed, SlotsTotal and BuildsWaiting are build slot load across every app, as counts only.
	SlotsUsed     int `json:"slots_used"`
	SlotsTotal    int `json:"slots_total"`
	BuildsWaiting int `json:"builds_waiting"`
	// PipelineJobs counts pipeline jobs running on this runner across every app.
	PipelineJobs int        `json:"pipeline_jobs"`
	LastSeenAt   *time.Time `json:"last_seen_at,omitempty"`
}

// hubQueueRunners lists builders and pipeline runners with their load, never app names,
// plus a name lookup where the empty node id is the control plane.
func (rt *Router) hubQueueRunners(ctx context.Context, active []store.HubJob) ([]hubqRunner, func(string) string) {
	// ref: 3689af1d7254
	jobs := map[string]int{}
	for _, j := range active {
		if j.Status == store.PipelineStatusRunning {
			jobs[j.NodeID]++
		}
	}
	names := map[string]string{"": hubqControlPlane}
	out := []hubqRunner{}
	for _, n := range rt.buildRunnerList(ctx) {
		status, health := runnerStatus(n)
		row := hubqRunner{ID: n.ID, Name: n.Name, Kind: "node", Status: status, Health: health, Pressure: n.Pressure,
			SlotsUsed: n.SlotsUsed, SlotsTotal: n.SlotsTotal, BuildsWaiting: n.Waiting}
		key := n.ID
		if row.Name == "" {
			row.Name = n.ID
		}
		if n.Local {
			row.Kind, key = "control_plane", ""
		} else {
			names[n.ID] = row.Name
		}
		row.PipelineJobs = jobs[key]
		delete(jobs, key)
		if row.Pressure == "" {
			row.Pressure = build.PressureUnknown
		}
		if !n.LastSeen.IsZero() {
			seen := n.LastSeen
			row.LastSeenAt = &seen
		}
		out = append(out, row)
	}
	// Nodes running pipeline jobs without being build runners still carry load.
	var rest []string
	for id := range jobs {
		rest = append(rest, id)
	}
	sort.Strings(rest)
	for _, id := range rest {
		out = append(out, hubqRunner{ID: id, Name: id, Kind: "node", Status: "busy", Health: build.PressureUnknown,
			Pressure: build.PressureUnknown, PipelineJobs: jobs[id]})
	}
	return out, func(id string) string {
		if n := names[id]; n != "" {
			return n
		}
		return id
	}
}

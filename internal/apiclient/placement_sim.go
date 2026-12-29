package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// SimulatedPlacement is one workload in a placement or failure simulation.
type SimulatedPlacement struct {
	Name     string `json:"name"`
	From     string `json:"from_node_id,omitempty"`
	NodeID   string `json:"node_id,omitempty"`
	NodeName string `json:"node_name,omitempty"`
	Zone     string `json:"zone,omitempty"`
	Why      string `json:"why,omitempty"`
	Unplaced string `json:"unplaced,omitempty"`
}

// PlacementSimulation is the body of GET /api/v1/nodes/placement-simulation.
type PlacementSimulation struct {
	Request struct {
		CPUMilli  int64  `json:"cpu_milli"`
		MemoryMiB int64  `json:"memory_mib"`
		Count     int    `json:"count"`
		Selector  string `json:"selector,omitempty"`
	} `json:"request"`
	Placed   []SimulatedPlacement `json:"placed"`
	Unplaced int                  `json:"unplaced"`
	Zones    []ZoneSummary        `json:"zones"`
	// Nodes is the per node reserved versus used memory report.
	Nodes []NodeReservation `json:"nodes,omitempty"`
}

// NodeReservation compares memory apps reserved on a node with what it uses.
type NodeReservation struct {
	NodeID              string `json:"node_id"`
	Name                string `json:"name"`
	CPUMilliReserved    int64  `json:"cpu_milli_reserved"`
	CPUMilliCapacity    int64  `json:"cpu_milli_capacity,omitempty"`
	MemoryReservedBytes int64  `json:"memory_reserved_bytes"`
	MemoryCapacityBytes int64  `json:"memory_capacity_bytes,omitempty"`
	MemoryUsedBytes     int64  `json:"memory_used_bytes,omitempty"`
	MemoryStrandedBytes int64  `json:"memory_stranded_bytes"`
}

// FailureSimulation is the body of GET /api/v1/nodes/failure-simulation.
type FailureSimulation struct {
	Zone     string               `json:"zone,omitempty"`
	Node     string               `json:"node,omitempty"`
	Lost     []string             `json:"lost_node_ids"`
	Count    int                  `json:"displaced"`
	Placed   []SimulatedPlacement `json:"placed"`
	Unplaced int                  `json:"unplaced"`
	Zones    []ZoneSummary        `json:"zones"`
	// ControlPlaneLost is true when Levelrail itself runs on a lost server.
	ControlPlaneLost bool           `json:"control_plane_lost"`
	Data             ServerLossData `json:"data"`
}

// ServerLossItem is one piece of data stored on a lost server.
type ServerLossItem struct {
	// Kind is volume, database or host_path.
	Kind string `json:"kind"`
	App  string `json:"app,omitempty"`
	Name string `json:"name"`
	// Status is proven, stale, failing, never, local_only, no_backup or unknown.
	Status           string `json:"status"`
	BackupAgeSeconds int64  `json:"backup_age_seconds,omitempty"`
	LastProvenAt     string `json:"last_proven_at,omitempty"`
}

// ServerLossData counts the data on lost servers by what is known about restoring it.
type ServerLossData struct {
	Items    []ServerLossItem `json:"items"`
	Proven   int              `json:"proven"`
	Unproven int              `json:"unproven"`
	NoBackup int              `json:"no_backup"`
	Unknown  int              `json:"unknown"`
	// OldestProvenBackupAgeSeconds covers proven items only.
	OldestProvenBackupAgeSeconds int64 `json:"oldest_proven_backup_age_seconds,omitempty"`
}

// SimulatePlacement asks where count apps asking for cpuMilli and memoryMiB would land.
func (c *Client) SimulatePlacement(ctx context.Context, cpuMilli, memoryMiB int64, count int, selector string) (PlacementSimulation, error) {
	q := url.Values{}
	q.Set("cpu_milli", strconv.FormatInt(cpuMilli, 10))
	q.Set("memory_mib", strconv.FormatInt(memoryMiB, 10))
	q.Set("count", strconv.Itoa(count))
	if selector != "" {
		q.Set("selector", selector)
	}
	return getJSON[PlacementSimulation](ctx, c, "/api/v1/nodes/placement-simulation?"+q.Encode())
}

// SimulateFailure asks what would happen if a zone or one node were lost.
func (c *Client) SimulateFailure(ctx context.Context, zone, node string) (FailureSimulation, error) {
	q := url.Values{}
	if zone != "" {
		q.Set("zone", zone)
	}
	if node != "" {
		q.Set("node", node)
	}
	return getJSON[FailureSimulation](ctx, c, "/api/v1/nodes/failure-simulation?"+q.Encode())
}

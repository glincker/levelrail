package apiclient

import (
	"context"
	"time"
)

// FleetWorkloads counts the apps and databases the caller can read.
type FleetWorkloads struct {
	Apps      int `json:"apps"`
	Databases int `json:"databases"`
	Healthy   int `json:"healthy"`
	Unhealthy int `json:"unhealthy"`
	Other     int `json:"other"`
}

// FleetProject is one project with visible resources.
type FleetProject struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Apps      int    `json:"apps"`
	Databases int    `json:"databases"`
	Unhealthy int    `json:"unhealthy"`
}

// FleetServer is one server; MonthlyCost is nil when no price is set.
type FleetServer struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Cloud       string   `json:"cloud,omitempty"`
	Region      string   `json:"region,omitempty"`
	Online      bool     `json:"online"`
	MonthlyCost *float64 `json:"monthly_cost"`
}

// FleetGroup counts servers in one cloud or region.
type FleetGroup struct {
	Name    string `json:"name"`
	Servers int    `json:"servers"`
}

// FleetCost is the known monthly bill; Amount is nil when no server has a price.
type FleetCost struct {
	Amount          *float64 `json:"amount"`
	Currency        string   `json:"currency"`
	PricedServers   int      `json:"priced_servers"`
	UnpricedServers int      `json:"unpriced_servers"`
}

// FleetRisk is one open risk.
type FleetRisk struct {
	Kind         string `json:"kind"`
	ResourceKind string `json:"resource_kind"`
	Resource     string `json:"resource"`
	ServerID     string `json:"server_id,omitempty"`
}

// FleetChange is one recent deploy or server move.
type FleetChange struct {
	Kind         string    `json:"kind"`
	ResourceKind string    `json:"resource_kind"`
	Resource     string    `json:"resource"`
	Status       string    `json:"status"`
	At           time.Time `json:"at"`
}

// FleetSummary mirrors GET /api/v1/fleet/summary. Server fields are empty without root access.
type FleetSummary struct {
	GeneratedAt time.Time      `json:"generated_at"`
	Workloads   FleetWorkloads `json:"workloads"`
	Projects    []FleetProject `json:"projects"`
	// ServersVisible is false when the caller may not read servers.
	ServersVisible bool          `json:"servers_visible"`
	Servers        []FleetServer `json:"servers"`
	Clouds         []FleetGroup  `json:"clouds"`
	Regions        []FleetGroup  `json:"regions"`
	MonthlyCost    *FleetCost    `json:"monthly_cost"`
	Risks          []FleetRisk   `json:"risks"`
	Changes        []FleetChange `json:"changes"`
}

// GetFleetSummary calls GET /api/v1/fleet/summary.
func (c *Client) GetFleetSummary(ctx context.Context) (FleetSummary, error) {
	// ref: 02b0efe4752b
	return getJSON[FleetSummary](ctx, c, "/api/v1/fleet/summary")
}

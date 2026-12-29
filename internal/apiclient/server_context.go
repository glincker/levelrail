package apiclient

import "context"

// ServerContext is GET /api/v1/server-context: names only, filtered to the caller.
type ServerContext struct {
	Caller    ServerContextCaller     `json:"caller"`
	Projects  []ServerContextProject  `json:"projects"`
	Apps      []ServerContextApp      `json:"apps"`
	Databases []ServerContextDatabase `json:"databases"`
	Domains   []ServerContextDomain   `json:"domains"`
	// Servers is listed only for callers who may list nodes.
	Servers  []ServerContextServer   `json:"servers"`
	Problems []ServerContextProblem  `json:"problems"`
	Freezes  []ServerContextFreeze   `json:"freezes"`
	Incident []ServerContextIncident `json:"incidents"`
	// Omitted counts entries dropped per section to stay under the size limit.
	Omitted map[string]int `json:"omitted,omitempty"`
	// Unavailable names sections this caller cannot read or the server cannot report.
	Unavailable []string `json:"unavailable,omitempty"`
	GeneratedAt string   `json:"generated_at"`
}

// ServerContextCaller says what the calling identity may do.
type ServerContextCaller struct {
	Kind      string   `json:"kind"`
	Abilities []string `json:"abilities"`
	// LimitedByPolicies is true when IAM policies can narrow or widen single resources.
	LimitedByPolicies bool `json:"limited_by_policies"`
}

// ServerContextProject is one visible project.
type ServerContextProject struct {
	Name string `json:"name"`
}

// ServerContextApp is one readable app.
type ServerContextApp struct {
	Name         string `json:"name"`
	Project      string `json:"project,omitempty"`
	LastDeployAt string `json:"last_deploy_at,omitempty"`
}

// ServerContextDatabase is one readable database and the age of its newest good backup.
type ServerContextDatabase struct {
	Name    string `json:"name"`
	Engine  string `json:"engine"`
	Project string `json:"project,omitempty"`
	// Backup is ok, none_recent or unknown.
	Backup         string `json:"backup"`
	BackupAgeHours int    `json:"backup_age_hours,omitempty"`
}

// ServerContextDomain is one domain of a readable app.
type ServerContextDomain struct {
	Domain string `json:"domain"`
	App    string `json:"app"`
}

// ServerContextServer is one node, without its address.
type ServerContextServer struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Schedulable bool   `json:"schedulable"`
}

// ServerContextProblem is one open attention item, without its detail text.
type ServerContextProblem struct {
	Severity string `json:"severity"`
	Kind     string `json:"kind"`
	Subject  string `json:"subject"`
	Title    string `json:"title"`
}

// ServerContextFreeze is one enabled deploy freeze, without its reason.
type ServerContextFreeze struct {
	Name   string `json:"name"`
	Scope  string `json:"scope"`
	Active bool   `json:"active"`
	Until  string `json:"until,omitempty"`
}

// ServerContextIncident is one unresolved incident.
type ServerContextIncident struct {
	Title  string `json:"title"`
	State  string `json:"state"`
	Impact string `json:"impact,omitempty"`
}

// GetServerContext calls GET /api/v1/server-context.
func (c *Client) GetServerContext(ctx context.Context) (ServerContext, error) {
	// ref: 30a9b00b3cc0
	return getJSON[ServerContext](ctx, c, "/api/v1/server-context")
}

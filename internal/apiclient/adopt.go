package apiclient

import "context"

// AdoptNote is one coded finding about a discovered workload.
type AdoptNote struct {
	Code    string `json:"code"`
	Subject string `json:"subject,omitempty"`
	Message string `json:"message"`
}

// AdoptEnvName is an environment variable name, never its value.
type AdoptEnvName struct {
	Name   string `json:"name"`
	Secret bool   `json:"secret"`
}

// AdoptPort is a container port; HostPort 0 means exposed but not published.
type AdoptPort struct {
	ContainerPort int    `json:"container_port"`
	Protocol      string `json:"protocol"`
	HostIP        string `json:"host_ip,omitempty"`
	HostPort      int    `json:"host_port,omitempty"`
}

// AdoptMount is one volume or bind mount.
type AdoptMount struct {
	Type     string `json:"type"`
	Name     string `json:"name,omitempty"`
	Source   string `json:"source,omitempty"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only"`
}

// AdoptContainer is one unmanaged container.
type AdoptContainer struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Image          string         `json:"image"`
	State          string         `json:"state"`
	Kind           string         `json:"kind"`
	Engine         string         `json:"engine,omitempty"`
	Ports          []AdoptPort    `json:"ports"`
	Mounts         []AdoptMount   `json:"mounts"`
	Networks       []string       `json:"networks"`
	NetworkMode    string         `json:"network_mode,omitempty"`
	RestartPolicy  string         `json:"restart_policy"`
	ComposeProject string         `json:"compose_project,omitempty"`
	ComposeService string         `json:"compose_service,omitempty"`
	Env            []AdoptEnvName `json:"env"`
}

// AdoptResource is something adoption would create.
type AdoptResource struct {
	Type   string `json:"type"`
	Name   string `json:"name"`
	Image  string `json:"image,omitempty"`
	Engine string `json:"engine,omitempty"`
}

// AdoptCandidate is a compose project or a standalone container with its preview.
type AdoptCandidate struct {
	ID                string           `json:"id"`
	Name              string           `json:"name"`
	Kind              string           `json:"kind"`
	ComposeWorkingDir string           `json:"compose_working_dir,omitempty"`
	ComposeFiles      string           `json:"compose_files,omitempty"`
	Containers        []AdoptContainer `json:"containers"`
	WouldCreate       []AdoptResource  `json:"would_create"`
	CannotCarry       []AdoptNote      `json:"cannot_carry"`
	Risks             []AdoptNote      `json:"risks"`
	Unknowns          []AdoptNote      `json:"unknowns"`
}

// AdoptReport is the read-only discovery of unmanaged containers.
type AdoptReport struct {
	Candidates []AdoptCandidate `json:"candidates"`
	Managed    int              `json:"managed_excluded"`
}

// AdoptDiscovery calls GET /api/v1/migration/adopt/discovery.
func (c *Client) AdoptDiscovery(ctx context.Context) (AdoptReport, error) {
	// ref: e8b4dcc19b6b
	return getJSON[AdoptReport](ctx, c, "/api/v1/migration/adopt/discovery")
}

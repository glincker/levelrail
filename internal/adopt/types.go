// Package adopt classifies containers on a Docker host that nothing here manages
// and previews what adopting them would involve. It never changes the host.
package adopt

// Kind is what a discovered workload looks like.
type Kind string

// The kinds a workload is classified into.
const (
	KindApp      Kind = "app"
	KindDatabase Kind = "database"
	KindCompose  Kind = "compose_project"
	KindUnknown  Kind = "unknown"
)

// Choice is what we suggest doing with a discovered candidate.
type Choice string

// The suggestions a candidate can carry.
const (
	ChoiceManage Choice = "manage"
	ChoiceWatch  Choice = "watch"
	ChoiceIgnore Choice = "ignore"
)

// Note is one coded finding; Subject names the port, path or volume it is about.
type Note struct {
	Code    string `json:"code"`
	Subject string `json:"subject,omitempty"`
	Message string `json:"message"`
}

// EnvName is an environment variable name, never its value.
type EnvName struct {
	Name   string `json:"name"`
	Secret bool   `json:"secret"`
}

// Port is a container port; host_port 0 means exposed but not published.
type Port struct {
	ContainerPort int    `json:"container_port"`
	Protocol      string `json:"protocol"`
	HostIP        string `json:"host_ip,omitempty"`
	HostPort      int    `json:"host_port,omitempty"`
}

// Mount is one volume or bind mount.
type Mount struct {
	Type     string `json:"type"`
	Name     string `json:"name,omitempty"`
	Source   string `json:"source,omitempty"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only"`
}

// Container is one unmanaged container with its classification.
type Container struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Image          string    `json:"image"`
	State          string    `json:"state"`
	Kind           Kind      `json:"kind"`
	Engine         string    `json:"engine,omitempty"`
	Ports          []Port    `json:"ports"`
	Mounts         []Mount   `json:"mounts"`
	Networks       []string  `json:"networks"`
	NetworkMode    string    `json:"network_mode,omitempty"`
	RestartPolicy  string    `json:"restart_policy"`
	ComposeProject string    `json:"compose_project,omitempty"`
	ComposeService string    `json:"compose_service,omitempty"`
	Env            []EnvName `json:"env"`
}

// Resource is something adoption would create.
type Resource struct {
	Type   string `json:"type"`
	Name   string `json:"name"`
	Image  string `json:"image,omitempty"`
	Engine string `json:"engine,omitempty"`
}

// Candidate is one adoptable unit: a compose project or a standalone container.
type Candidate struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// Suggestion is advice only; SuggestionReason is a stable code for it.
	Suggestion        Choice `json:"suggestion"`
	SuggestionReason  string `json:"suggestion_reason"`
	ComposeWorkingDir string `json:"compose_working_dir,omitempty"`
	ComposeFiles      string `json:"compose_files,omitempty"`
	// Adopted means the control plane already records this stack as managed where it is.
	Adopted     bool        `json:"adopted,omitempty"`
	Containers  []Container `json:"containers"`
	WouldCreate []Resource  `json:"would_create"`
	CannotCarry []Note      `json:"cannot_carry"`
	Risks       []Note      `json:"risks"`
	Unknowns    []Note      `json:"unknowns"`
}

// Report is the whole read-only discovery result.
type Report struct {
	Candidates []Candidate `json:"candidates"`
	// Managed counts containers left out because this or another instance manages them.
	Managed int `json:"managed_excluded"`
	// Unreadable counts containers Docker could not describe, so they are not listed.
	Unreadable int `json:"unreadable,omitempty"`
}

// ref: 775cf168170e

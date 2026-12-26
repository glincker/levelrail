package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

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
	Suggestion        string           `json:"suggestion"`
	SuggestionReason  string           `json:"suggestion_reason"`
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

// AdoptFolderVolume is data a folder project uses: copied, or reused in place.
type AdoptFolderVolume struct {
	Service string `json:"service"`
	Kind    string `json:"kind"`
	Source  string `json:"source"`
	Dest    string `json:"dest,omitempty"`
	Target  string `json:"target"`
	Missing bool   `json:"missing,omitempty"`
}

// AdoptFolderProject is one compose project found in a folder.
type AdoptFolderProject struct {
	Name     string `json:"name"`
	AppName  string `json:"app_name"`
	Path     string `json:"path"`
	File     string `json:"compose_file"`
	Services []struct {
		Name  string `json:"name"`
		Image string `json:"image"`
	} `json:"services"`
	Volumes  []AdoptFolderVolume `json:"volumes"`
	Env      []AdoptEnvName      `json:"env"`
	Warnings []AdoptNote         `json:"warnings"`
	Blockers []AdoptNote         `json:"blockers"`
	Running  bool                `json:"running"`
}

// AdoptFolderScan is the compose projects under a folder on the server.
type AdoptFolderScan struct {
	Root      string               `json:"root"`
	Projects  []AdoptFolderProject `json:"projects"`
	Truncated bool                 `json:"truncated"`
}

// AdoptFolderApply asks to move one project in. Confirm acknowledges the preview.
type AdoptFolderApply struct {
	Path    string `json:"path"`
	Project string `json:"project"`
	Name    string `json:"name,omitempty"`
	Confirm bool   `json:"confirm"`
}

// AdoptFolderResult is the stopped app that was created and what was copied.
type AdoptFolderResult struct {
	App      string   `json:"app"`
	Services []string `json:"services"`
	Volumes  []struct {
		Source string `json:"source"`
		Dest   string `json:"dest"`
		Status string `json:"status"`
		Error  string `json:"error,omitempty"`
	} `json:"volumes"`
	Warnings []AdoptNote `json:"warnings"`
}

// AdoptFolders calls GET /api/v1/migration/adopt/folders.
func (c *Client) AdoptFolders(ctx context.Context, path string) (AdoptFolderScan, error) {
	return getJSON[AdoptFolderScan](ctx, c, "/api/v1/migration/adopt/folders?"+url.Values{"path": {path}}.Encode())
}

// ApplyAdoptFolder calls POST /api/v1/migration/adopt/folders/apply.
func (c *Client) ApplyAdoptFolder(ctx context.Context, req AdoptFolderApply) (AdoptFolderResult, error) {
	var out AdoptFolderResult
	err := c.do(ctx, http.MethodPost, "/api/v1/migration/adopt/folders/apply", req, &out)
	return out, err
}

// AdoptInPlaceRecord is one stack an in-place adopt would record or has recorded.
type AdoptInPlaceRecord struct {
	Name       string           `json:"name"`
	Containers []AdoptContainer `json:"containers"`
}

// AdoptInPlaceResult proves the host was left alone.
type AdoptInPlaceResult struct {
	Adopted          []string `json:"adopted"`
	Restarts         int      `json:"restarts"`
	PortsIdentical   bool     `json:"ports_identical"`
	VolumesIdentical bool     `json:"volumes_identical"`
}

// AdoptInPlace is the plan, plus the result when it was applied.
type AdoptInPlace struct {
	Plan struct {
		Records []AdoptInPlaceRecord `json:"records"`
		Skipped []AdoptNote          `json:"skipped"`
	} `json:"plan"`
	Result *AdoptInPlaceResult `json:"result,omitempty"`
}

// AdoptExport is the move-back compose export of an adopted stack.
type AdoptExport struct {
	App   string `json:"app"`
	Files []struct {
		Name    string `json:"name"`
		Content string `json:"content"`
	} `json:"files"`
}

// AdoptInPlace calls POST /api/v1/migration/adopt/in-place; apply false only plans.
func (c *Client) AdoptInPlace(ctx context.Context, apply bool) (AdoptInPlace, error) {
	var out AdoptInPlace
	err := c.do(ctx, http.MethodPost, "/api/v1/migration/adopt/in-place", map[string]bool{"apply": apply}, &out)
	return out, err
}

// AdoptExport calls GET /api/v1/migration/adopt/in-place/export.
func (c *Client) AdoptExport(ctx context.Context, app string) (AdoptExport, error) {
	return getJSON[AdoptExport](ctx, c, "/api/v1/migration/adopt/in-place/export?"+url.Values{"app": {app}}.Encode())
}

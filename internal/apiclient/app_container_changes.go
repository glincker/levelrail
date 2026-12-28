package apiclient

import "context"

// ContainerFileChange is one path a container changed relative to its image.
type ContainerFileChange struct {
	Path       string   `json:"path"`
	Kind       string   `json:"kind"`
	Suspicious bool     `json:"suspicious"`
	Reasons    []string `json:"reasons"`
}

// ContainerChanges mirrors internal/api's containerChangesResource.
type ContainerChanges struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Total      int                   `json:"total"`
	Suspicious int                   `json:"suspicious"`
	Noise      int                   `json:"noise"`
	Omitted    int                   `json:"omitted"`
	Unchecked  int                   `json:"unchecked"`
	Truncated  bool                  `json:"truncated"`
	Entries    []ContainerFileChange `json:"entries"`
}

// AppContainerChanges mirrors internal/api's appContainerChangesResource.
type AppContainerChanges struct {
	App        string             `json:"app"`
	Status     string             `json:"status"`
	Suspicious int                `json:"suspicious"`
	Unchecked  int                `json:"unchecked"`
	Containers []ContainerChanges `json:"containers"`
	Lockdown   LockdownSuggestion `json:"lockdown"`
}

// LockdownSuggestion mirrors internal/hardening's Suggestion.
type LockdownSuggestion struct {
	Available     bool     `json:"available"`
	Reason        string   `json:"reason,omitempty"`
	AgeSeconds    int64    `json:"age_seconds"`
	MinAgeSeconds int64    `json:"min_age_seconds"`
	Tmpfs         []string `json:"tmpfs"`
	Volumes       []string `json:"volumes"`
	Blocked       []string `json:"blocked"`
	Truncated     bool     `json:"truncated"`
}

// GetAppContainerChanges calls GET /api/v1/apps/{name}/container-changes.
func (c *Client) GetAppContainerChanges(ctx context.Context, name string) (AppContainerChanges, error) {
	// ref: 442780cdf68f
	return getJSON[AppContainerChanges](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/container-changes")
}

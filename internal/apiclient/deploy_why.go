package apiclient

import "context"

// DeployWhyTemplate is one log cluster the deploy has and its last good deploy lacks.
type DeployWhyTemplate struct {
	TemplateID string `json:"template_id"`
	Template   string `json:"template"`
	Count      int    `json:"count"`
	Sample     string `json:"sample"`
}

// DeployWhyHealth is the last probe result of a deploy.
type DeployWhyHealth struct {
	Target     string `json:"target"`
	Success    bool   `json:"success"`
	StatusCode int    `json:"status_code,omitempty"`
	Error      string `json:"error,omitempty"`
}

// DeployWhyEnvBy says who last changed an env key since the last good deploy. Key names only.
type DeployWhyEnvBy struct {
	Key    string `json:"key"`
	Action string `json:"action"`
	Actor  string `json:"actor"`
	Source string `json:"source,omitempty"`
	At     string `json:"at"`
}

// DeployWhyEnvHint is one env contract rule the current env breaks. Never a value.
type DeployWhyEnvHint struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

// DeployWhyChange is a before and after pair for one scalar setting.
type DeployWhyChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// DeployWhyChanges is what differs from the last good deploy. Env keys by name only.
type DeployWhyChanges struct {
	Image      *DeployWhyChange `json:"image,omitempty"`
	Port       *DeployWhyChange `json:"port,omitempty"`
	EnvAdded   []string         `json:"env_added,omitempty"`
	EnvRemoved []string         `json:"env_removed,omitempty"`
	EnvChanged []string         `json:"env_changed,omitempty"`
	EnvBy      []DeployWhyEnvBy `json:"env_by,omitempty"`
}

// DeployWhy is the verdict from GET /api/v1/deploys/{id}/why.
type DeployWhy struct {
	DeployID         string              `json:"deploy_id"`
	Verdict          string              `json:"verdict"`
	ExitCode         *int                `json:"exit_code,omitempty"`
	OOMKilled        bool                `json:"oom_killed,omitempty"`
	Health           *DeployWhyHealth    `json:"health,omitempty"`
	BaselineID       string              `json:"baseline_deploy_id,omitempty"`
	NewTemplateCount int                 `json:"new_template_count"`
	NewTemplates     []DeployWhyTemplate `json:"new_templates"`
	Changes          *DeployWhyChanges   `json:"changes,omitempty"`
	EnvHints         []DeployWhyEnvHint  `json:"env_hints,omitempty"`
	Summary          []string            `json:"summary,omitempty"`
}

// DeployWhy calls GET /api/v1/deploys/{id}/why.
func (c *Client) DeployWhy(ctx context.Context, id string) (DeployWhy, error) {
	return getJSON[DeployWhy](ctx, c, "/api/v1/deploys/"+PathEscape(id)+"/why")
}

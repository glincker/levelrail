package apiclient

import (
	"context"
	"net/http"
)

// ReconfigureField is one install setting as it stands; Value is never set for a secret.
type ReconfigureField struct {
	Key         string `json:"key"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
	Value       string `json:"value,omitempty"`
	Generated   bool   `json:"generated,omitempty"`
	Editable    bool   `json:"editable"`
	File        bool   `json:"file,omitempty"`
}

// ReconfigureDomain is one domain the template offers.
type ReconfigureDomain struct {
	Service     string `json:"service"`
	Description string `json:"description,omitempty"`
	Value       string `json:"value"`
}

// ReconfigureForm is GET /api/v1/apps/{name}/template-reconfigure.
type ReconfigureForm struct {
	AppID      string              `json:"app_id"`
	TemplateID string              `json:"template_id"`
	Revision   int                 `json:"revision"`
	Fields     []ReconfigureField  `json:"fields"`
	Domains    []ReconfigureDomain `json:"domains"`
}

// ReconfigureRequest changes install answers; a domain set to "" is removed.
type ReconfigureRequest struct {
	Env      map[string]string `json:"env,omitempty"`
	Domains  map[string]string `json:"domains,omitempty"`
	Revision int               `json:"revision,omitempty"`
	DryRun   bool              `json:"dry_run,omitempty"`
}

// ReconfigureChange is one rewritten line.
type ReconfigureChange struct {
	Key  string `json:"key"`
	Path string `json:"path"`
	From string `json:"from"`
	To   string `json:"to"`
}

// ReconfigureResult is the diff, and Applied when it was deployed; Status is "held" when approval is needed.
type ReconfigureResult struct {
	AppID   string              `json:"app_id,omitempty"`
	Applied bool                `json:"applied"`
	Changes []ReconfigureChange `json:"changes,omitempty"`
	Kept    []string            `json:"kept,omitempty"`
	Status  string              `json:"status,omitempty"`
	Message string              `json:"message,omitempty"`
}

func reconfigurePath(name string) string {
	// ref: 231ea6329f44
	return "/api/v1/apps/" + PathEscape(name) + "/template-reconfigure"
}

// GetReconfigureForm reads an installed template's current settings.
func (c *Client) GetReconfigureForm(ctx context.Context, name string) (ReconfigureForm, error) {
	return getJSON[ReconfigureForm](ctx, c, reconfigurePath(name))
}

// ReconfigureTemplate previews (DryRun) or applies changed install answers.
func (c *Client) ReconfigureTemplate(ctx context.Context, name string, req ReconfigureRequest) (ReconfigureResult, error) {
	var out ReconfigureResult
	err := c.do(ctx, http.MethodPost, reconfigurePath(name), req, &out)
	return out, err
}

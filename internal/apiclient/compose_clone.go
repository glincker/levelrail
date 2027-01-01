package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// ComposeCloneRequest copies a compose stack under a new app name.
type ComposeCloneRequest struct {
	NewName      string `json:"new_name"`
	Domains      string `json:"domains,omitempty"`
	DomainSuffix string `json:"domain_suffix,omitempty"`
	CopySecrets  bool   `json:"copy_secrets,omitempty"`
	CopyData     bool   `json:"copy_data,omitempty"`
	// RelinkDatabases connects the copy to the same databases.
	RelinkDatabases bool              `json:"relink_databases,omitempty"`
	Variables       map[string]string `json:"variables,omitempty"`
}

// ComposeCloneName pairs a source value with the copy's, To empty when dropped.
type ComposeCloneName struct {
	Service string `json:"service"`
	From    string `json:"from"`
	To      string `json:"to,omitempty"`
}

// ComposeDatabaseLink is what a stack copy or move does with one database link.
type ComposeDatabaseLink struct {
	Service  string `json:"service"`
	EnvVar   string `json:"env_var"`
	Database string `json:"database_name"`
	Action   string `json:"action"`
}

// ComposeClonePlan is GET /api/v1/apps/{name}/compose/clone/preview.
type ComposeClonePlan struct {
	AppID            string             `json:"app_id"`
	NewName          string             `json:"new_name"`
	Revision         int                `json:"revision"`
	Services         []ComposeCloneName `json:"services"`
	Volumes          []ComposeCloneName `json:"volumes"`
	Domains          []ComposeCloneName `json:"domains"`
	GeneratedSecrets bool               `json:"generated_secrets,omitempty"`
	Blockers         []string           `json:"blockers,omitempty"`
	Warnings         []string           `json:"warnings,omitempty"`
	Variables        []string           `json:"variables,omitempty"`

	DatabaseLinks []ComposeDatabaseLink `json:"database_links,omitempty"`
}

// ComposeCloned is the answer to a clone; Status is "held" when approval is needed.
type ComposeCloned struct {
	AppID      string `json:"app_id,omitempty"`
	ClonedFrom string `json:"cloned_from,omitempty"`
	Status     string `json:"status,omitempty"`
	Message    string `json:"message,omitempty"`
}

func composeClonePath(name string) string {
	// ref: dc803354de5f
	return "/api/v1/apps/" + PathEscape(name) + "/compose/clone"
}

// PreviewComposeClone plans a clone without writing anything; Variables of req are ignored.
func (c *Client) PreviewComposeClone(ctx context.Context, name string, req ComposeCloneRequest) (ComposeClonePlan, error) {
	q := url.Values{"new_name": {req.NewName}, "domains": {req.Domains}, "domain_suffix": {req.DomainSuffix},
		"copy_secrets": {strconv.FormatBool(req.CopySecrets)}, "copy_data": {strconv.FormatBool(req.CopyData)},
		"relink_databases": {strconv.FormatBool(req.RelinkDatabases)}}
	return getJSON[ComposeClonePlan](ctx, c, composeClonePath(name)+"/preview?"+q.Encode())
}

// CloneComposeStack deploys a copy of the stack under req.NewName.
func (c *Client) CloneComposeStack(ctx context.Context, name string, req ComposeCloneRequest) (ComposeCloned, error) {
	var out ComposeCloned
	err := c.do(ctx, http.MethodPost, policyOverridePath(ctx, composeClonePath(name)), req, &out)
	return out, err
}

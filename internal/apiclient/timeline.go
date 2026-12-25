package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// TimelineRef points at the record behind a timeline item.
type TimelineRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// TimelineItem mirrors internal/api's timelineItem.
type TimelineItem struct {
	ID     string       `json:"id"`
	At     string       `json:"at"`
	Kind   string       `json:"kind"`
	Status string       `json:"status"`
	Actor  string       `json:"actor"`
	Title  string       `json:"title"`
	Detail string       `json:"detail,omitempty"`
	URL    string       `json:"url,omitempty"`
	Ref    *TimelineRef `json:"ref,omitempty"`
}

// TimelineResponse mirrors internal/api's timelineResponse.
type TimelineResponse struct {
	Items      []TimelineItem `json:"items"`
	NextCursor string         `json:"next_cursor,omitempty"`
}

// PendingChange mirrors internal/api's pendingChange.
type PendingChange struct {
	Kind  string   `json:"kind"`
	Keys  []string `json:"keys,omitempty"`
	Since string   `json:"since"`
}

// PendingChanges mirrors internal/api's pendingChangesResource.
type PendingChanges struct {
	Pending     bool            `json:"pending"`
	Changes     []PendingChange `json:"changes"`
	ApplyAction string          `json:"apply_action"`
	// Released is set where saved changes need an approved deploy and the last release's settings are kept.
	Released *ReleasedStatus `json:"released,omitempty"`
}

// ReleasedStatus mirrors internal/api's releasedStatus: key names only, never values.
type ReleasedStatus struct {
	ReleasedAt string          `json:"released_at"`
	Stopped    bool            `json:"stopped"`
	Readable   bool            `json:"readable"`
	Waiting    int             `json:"waiting"`
	Changes    []PendingChange `json:"changes"`
	CanRelease bool            `json:"can_release"`
	// Plan goes to StartAppReleasing, so a start releases only the changes shown here.
	Plan    string `json:"plan,omitempty"`
	Message string `json:"message"`
}

// EditDomainsRequest mirrors internal/api's editDomainsRequest: Set, or Add
// and Remove.
type EditDomainsRequest struct {
	Set    *[]string `json:"set,omitempty"`
	Add    []string  `json:"add,omitempty"`
	Remove []string  `json:"remove,omitempty"`
	// Environment (ID, name or kind) targets that environment's own set.
	Environment string `json:"environment,omitempty"`
	// DNS is auto (default), off or preview. Replace overwrites a
	// conflicting record, RemoveDNS deletes records Levelrail created for
	// removed domains, Automation overrides the go-live policy.
	DNS        string                    `json:"dns,omitempty"`
	Replace    bool                      `json:"replace,omitempty"`
	RemoveDNS  bool                      `json:"remove_dns,omitempty"`
	Automation *DomainAutomationOverride `json:"automation,omitempty"`
}

// EditDomainsResult mirrors internal/api's editDomainsResponse.
type EditDomainsResult struct {
	App           string            `json:"app"`
	Domains       []string          `json:"domains"`
	Changed       bool              `json:"changed"`
	EnvironmentID string            `json:"environment_id,omitempty"`
	DNSResults    []DomainDNSResult `json:"dns_results,omitempty"`
	GoLive        []GoLiveResult    `json:"go_live,omitempty"`
	Hints         []DomainAddHint   `json:"hints,omitempty"`
}

// DomainAddHint mirrors the api's domainAddHint.
type DomainAddHint struct {
	Domain string `json:"domain"`
	DNS    *struct {
		Status   string   `json:"status"`
		Found    []string `json:"found,omitempty"`
		Expected []string `json:"expected,omitempty"`
		Record   *struct {
			Type  string `json:"type"`
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"record,omitempty"`
	} `json:"dns,omitempty"`
	Port *struct {
		Port         int    `json:"port"`
		Source       string `json:"source"`
		Saved        int    `json:"saved"`
		Matches      bool   `json:"matches"`
		Alternatives []int  `json:"alternatives,omitempty"`
	} `json:"port,omitempty"`
}

// GetAppEnvironmentDomains calls GET /api/v1/apps/{name}/environment-domains.
func (c *Client) GetAppEnvironmentDomains(ctx context.Context, name string) (AppEnvironmentDomains, error) {
	return getJSON[AppEnvironmentDomains](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/environment-domains")
}

// GetIngressConnectivity calls GET /api/v1/ingress/connectivity.
func (c *Client) GetIngressConnectivity(ctx context.Context) (IngressConnectivity, error) {
	return getJSON[IngressConnectivity](ctx, c, "/api/v1/ingress/connectivity")
}

// EditAppDomains calls PATCH /api/v1/apps/{name}/domains, which changes only
// the domain list.
func (c *Client) EditAppDomains(ctx context.Context, name string, req EditDomainsRequest) (EditDomainsResult, error) {
	var out EditDomainsResult
	err := c.do(ctx, http.MethodPatch, "/api/v1/apps/"+PathEscape(name)+"/domains", req, &out)
	return out, err
}

// ApplyPendingResult mirrors internal/api's applyPendingResult.
type ApplyPendingResult struct {
	AttemptID string `json:"attempt_id,omitempty"`
}

// GetAppTimeline calls GET /api/v1/apps/{name}/timeline. limit 0 keeps the
// server default; before is the previous page's next_cursor.
func (c *Client) GetAppTimeline(ctx context.Context, name string, limit int, before string) (TimelineResponse, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if before != "" {
		q.Set("before", before)
	}
	path := "/api/v1/apps/" + PathEscape(name) + "/timeline"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	return getJSON[TimelineResponse](ctx, c, path)
}

// GetPendingChanges calls GET /api/v1/apps/{name}/pending-changes.
func (c *Client) GetPendingChanges(ctx context.Context, name string) (PendingChanges, error) {
	return getJSON[PendingChanges](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/pending-changes")
}

// ApplyPendingChanges calls POST /api/v1/apps/{name}/apply-pending.
func (c *Client) ApplyPendingChanges(ctx context.Context, name string) (ApplyPendingResult, error) {
	return c.ApplyPendingChangesFor(ctx, name, "")
}

// ApplyPendingChangesFor is ApplyPendingChanges with a reason the audit trail
// records; the server only accepts its known reasons.
func (c *Client) ApplyPendingChangesFor(ctx context.Context, name, reason string) (ApplyPendingResult, error) {
	var out ApplyPendingResult
	path := "/api/v1/apps/" + PathEscape(name) + "/apply-pending"
	if reason != "" {
		path += "?reason=" + url.QueryEscape(reason)
	}
	err := c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// DeleteSecret calls DELETE /api/v1/apps/{name}/secrets/{key}: removes the
// value and undeclares the key. force overrides a locked key.
func (c *Client) DeleteSecret(ctx context.Context, name, key string, force bool) error {
	path := "/api/v1/apps/" + PathEscape(name) + "/secrets/" + PathEscape(key)
	if force {
		path += "?force=true"
	}
	return c.del(ctx, path)
}

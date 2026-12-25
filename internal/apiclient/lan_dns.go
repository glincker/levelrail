package apiclient

import (
	"context"
	"net/http"
	"time"
)

const lanDNSPath = "/api/v1/settings/lan-dns"

// LANDNSRecord is one entry on the local DNS server.
type LANDNSRecord struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

// LANDNSTaken is a wanted name that holds an entry made by somebody else.
type LANDNSTaken struct {
	Name string   `json:"name"`
	Want string   `json:"want"`
	Have []string `json:"have"`
}

// LANDNSHeld is a name that is published only after a person confirms it.
type LANDNSHeld struct {
	Name string `json:"name"`
	App  string `json:"app"`
}

// LANDNSPlan is what a confirmed request would change. Hash is sent back to confirm it.
type LANDNSPlan struct {
	Address   string         `json:"address,omitempty"`
	Add       []LANDNSRecord `json:"add"`
	Remove    []LANDNSRecord `json:"remove"`
	Conflicts []LANDNSTaken  `json:"conflicts"`
	Present   []LANDNSRecord `json:"present"`
	Skipped   []string       `json:"skipped"`
	NewZones  []string       `json:"new_zones"`
	Pending   []LANDNSHeld   `json:"pending"`
	Hash      string         `json:"hash"`
}

// LANDNSRun is what one sync really did.
type LANDNSRun struct {
	At        time.Time      `json:"at"`
	Trigger   string         `json:"trigger"`
	Actor     string         `json:"actor,omitempty"`
	Added     []LANDNSRecord `json:"added"`
	Removed   []LANDNSRecord `json:"removed"`
	Conflicts []LANDNSTaken  `json:"conflicts"`
	Skipped   []string       `json:"skipped"`
	Pending   []LANDNSHeld   `json:"pending"`
	Error     string         `json:"error,omitempty"`
}

// LANDNSResult is a preview, or the outcome when Run is set.
type LANDNSResult struct {
	DryRun   bool           `json:"dry_run"`
	Plan     LANDNSPlan     `json:"plan"`
	Run      *LANDNSRun     `json:"run,omitempty"`
	Leftover []LANDNSRecord `json:"leftover,omitempty"`
	// LeftoverZones are zones a forced disconnect left on the server.
	LeftoverZones []string `json:"leftover_zones,omitempty"`
}

// LANDNSStatus mirrors GET /api/v1/settings/lan-dns. The credential is never returned.
type LANDNSStatus struct {
	Connected        bool           `json:"connected"`
	Kind             string         `json:"kind"`
	URL              string         `json:"url"`
	Username         string         `json:"username,omitempty"`
	Zone             string         `json:"zone"`
	Address          string         `json:"address,omitempty"`
	EffectiveAddress string         `json:"effective_address,omitempty"`
	ConnectedBy      string         `json:"connected_by,omitempty"`
	ConnectedAt      time.Time      `json:"connected_at,omitzero"`
	Records          []LANDNSRecord `json:"records"`
	LastRun          *LANDNSRun     `json:"last_run,omitempty"`
}

// LANDNSConfirm confirms the plan with PlanHash; the zero value only previews.
type LANDNSConfirm struct {
	Confirm  bool   `json:"confirm"`
	PlanHash string `json:"plan_hash,omitempty"`
}

// LANDNSConnect is the connect body.
type LANDNSConnect struct {
	Kind       string `json:"kind"`
	URL        string `json:"url"`
	Username   string `json:"username,omitempty"`
	Credential string `json:"credential,omitempty"` //nolint:gosec // request field, sent once and stored encrypted
	Zone       string `json:"zone"`
	Address    string `json:"address,omitempty"`
	LANDNSConfirm
}

// GetLANDNS calls GET /api/v1/settings/lan-dns.
func (c *Client) GetLANDNS(ctx context.Context) (LANDNSStatus, error) {
	// ref: e5e098d67948
	return getJSON[LANDNSStatus](ctx, c, lanDNSPath)
}

// ConnectLANDNS calls POST /api/v1/settings/lan-dns/connect.
func (c *Client) ConnectLANDNS(ctx context.Context, req LANDNSConnect) (LANDNSResult, error) {
	var out LANDNSResult
	err := c.do(ctx, http.MethodPost, lanDNSPath+"/connect", req, &out)
	return out, err
}

// SyncLANDNS calls POST /api/v1/settings/lan-dns/sync.
func (c *Client) SyncLANDNS(ctx context.Context, req LANDNSConfirm) (LANDNSResult, error) {
	var out LANDNSResult
	err := c.do(ctx, http.MethodPost, lanDNSPath+"/sync", req, &out)
	return out, err
}

// DisconnectLANDNS calls POST /api/v1/settings/lan-dns/disconnect.
func (c *Client) DisconnectLANDNS(ctx context.Context, req LANDNSConfirm, force bool) (LANDNSResult, error) {
	var out LANDNSResult
	body := struct {
		LANDNSConfirm
		Force bool `json:"force"`
	}{req, force}
	err := c.do(ctx, http.MethodPost, lanDNSPath+"/disconnect", body, &out)
	return out, err
}

package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// AWSHubCheck is the last inspection of the credential.
type AWSHubCheck struct {
	Status    string         `json:"status"`
	Valid     bool           `json:"valid"`
	Readable  []string       `json:"readable_kinds"`
	Missing   []string       `json:"missing_kinds"`
	Counts    map[string]int `json:"counts"`
	Account   string         `json:"account,omitempty"`
	CheckedAt time.Time      `json:"checked_at"`
}

// AWSHub mirrors GET /api/v1/aws. It never carries a key.
type AWSHub struct {
	Connected bool         `json:"connected"`
	Region    string       `json:"region,omitempty"`
	Mode      string       `json:"mode,omitempty"`
	Check     *AWSHubCheck `json:"check,omitempty"`
	CheckedAt time.Time    `json:"checked_at,omitzero"`
	Help      struct {
		TokenURL string `json:"token_url"`
		Scope    string `json:"scope"`
	} `json:"help"`
}

// AWSConnectRequest is the body of PUT /api/v1/aws. Empty keys mean the server's own credential chain.
type AWSConnectRequest struct {
	Region          string `json:"region"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	SessionToken    string `json:"session_token,omitempty"`
	RoleARN         string `json:"role_arn,omitempty"`
	AllowNarrower   bool   `json:"allow_narrower"`
}

// AWSItem is one inventory row.
type AWSItem struct {
	Provider  string            `json:"provider"`
	Kind      string            `json:"kind"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	Location  string            `json:"location"`
	Labels    map[string]string `json:"labels"`
	CreatedAt string            `json:"created_at"`
	Attrs     map[string]string `json:"attrs"`
}

// AWSInventoryPage mirrors GET /api/v1/aws/inventory.
type AWSInventoryPage struct {
	Kind   string    `json:"kind"`
	Items  []AWSItem `json:"items"`
	Total  int       `json:"total"`
	Limit  int       `json:"limit"`
	Offset int       `json:"offset"`
}

// GetAWSHub calls GET /api/v1/aws.
func (c *Client) GetAWSHub(ctx context.Context) (AWSHub, error) {
	// ref: 4bd6481d3842
	return getJSON[AWSHub](ctx, c, "/api/v1/aws")
}

// ConnectAWSHub calls PUT /api/v1/aws.
func (c *Client) ConnectAWSHub(ctx context.Context, req AWSConnectRequest) (AWSHub, error) {
	var out AWSHub
	err := c.do(ctx, http.MethodPut, "/api/v1/aws", req, &out)
	return out, err
}

// RecheckAWSHub calls POST /api/v1/aws/recheck.
func (c *Client) RecheckAWSHub(ctx context.Context) (AWSHub, error) {
	var out AWSHub
	err := c.do(ctx, http.MethodPost, "/api/v1/aws/recheck", nil, &out)
	return out, err
}

// DisconnectAWSHub calls DELETE /api/v1/aws.
func (c *Client) DisconnectAWSHub(ctx context.Context) error {
	return c.del(ctx, "/api/v1/aws")
}

// ListAWSInventory calls GET /api/v1/aws/inventory.
func (c *Client) ListAWSInventory(ctx context.Context, kind string, limit, offset int) (AWSInventoryPage, error) {
	q := url.Values{"kind": {kind}}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	return getJSON[AWSInventoryPage](ctx, c, "/api/v1/aws/inventory?"+q.Encode())
}

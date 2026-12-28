// Package proxmox reads inventory and backup state from a Proxmox VE API with an API token.
package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/tlspin"
)

const maxBody = 8 << 20

// Config is one connection. It is stored as one secret so the token never follows a changed URL.
type Config struct {
	URL     string `json:"url"`
	TokenID string `json:"token_id"`
	Secret  string `json:"secret"`
	// Fingerprint pins a self signed certificate (SHA-256, hex). Empty means normal verification.
	Fingerprint string `json:"fingerprint,omitempty"`
}

// ErrInvalidConfig marks a bad URL, token id or fingerprint.
var ErrInvalidConfig = errors.New("proxmox: invalid configuration")

// ErrUnauthorized means Proxmox refused the token.
var ErrUnauthorized = errors.New("proxmox: the API token was refused")

// Validate normalizes c in place.
func (c *Config) Validate() error {
	// ref: 4de00dfe94d4
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(c.URL), "/"))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" {
		return fmt.Errorf("%w: url must look like https://host:8006", ErrInvalidConfig)
	}
	c.URL = u.String()
	c.TokenID, c.Secret = strings.TrimSpace(c.TokenID), strings.TrimSpace(c.Secret)
	if !strings.Contains(c.TokenID, "@") || !strings.Contains(c.TokenID, "!") || strings.ContainsAny(c.TokenID, " =\r\n") {
		return fmt.Errorf("%w: token id must look like user@realm!name", ErrInvalidConfig)
	}
	if c.Secret == "" || strings.ContainsAny(c.Secret, " \r\n") {
		return fmt.Errorf("%w: token secret is required", ErrInvalidConfig)
	}
	c.Fingerprint = tlspin.Normalize(c.Fingerprint)
	if !tlspin.Valid(c.Fingerprint) {
		return fmt.Errorf("%w: fingerprint must be a SHA-256 fingerprint", ErrInvalidConfig)
	}
	return nil
}

// Client calls one Proxmox API.
type Client struct {
	cfg  Config
	http *http.Client
}

// New returns a client for a validated config.
func New(cfg Config, timeout time.Duration) *Client {
	return &Client{cfg: cfg, http: &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{TLSClientConfig: tlspin.Config(cfg.Fingerprint), Proxy: http.ProxyFromEnvironment},
		// A redirect would carry the token somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// get decodes the data field of one API answer.
func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.call(ctx, http.MethodGet, path, nil, out)
}

func (c *Client) call(ctx context.Context, method, path string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.URL+"/api2/json"+path, body)
	if err != nil {
		return fmt.Errorf("proxmox: build request: %w", err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Authorization", "PVEAPIToken="+c.cfg.TokenID+"="+c.cfg.Secret)
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("proxmox: request: %w", tlspin.Explain(err))
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return ErrUnauthorized
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("proxmox: %s answered %d", path, res.StatusCode)
	}
	env := struct {
		Data any `json:"data"`
	}{Data: out}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&env); err != nil {
		return fmt.Errorf("proxmox: unreadable answer from %s: %w", path, err)
	}
	return nil
}

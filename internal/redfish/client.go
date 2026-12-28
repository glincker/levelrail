// Package redfish reads power state, sensors and the event log of a server management controller.
package redfish

import (
	"bytes"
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

const maxBody = 4 << 20

// Config is one BMC connection, stored as one secret.
type Config struct {
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
	// Fingerprint pins the usual self signed BMC certificate (SHA-256, hex).
	Fingerprint string `json:"fingerprint,omitempty"`
}

var (
	// ErrInvalid marks bad input.
	ErrInvalid = errors.New("redfish: invalid input")
	// ErrUnauthorized means the BMC refused the login.
	ErrUnauthorized = errors.New("redfish: the BMC refused the login")
	// ErrUnsupported means the BMC does not offer what was asked.
	ErrUnsupported = errors.New("redfish: the BMC does not support this")
)

// APIError is a failure answered by the BMC.
type APIError struct{ Status int }

func (e *APIError) Error() string { return fmt.Sprintf("redfish: the BMC answered %d", e.Status) }

// Validate normalizes c in place. Only https, so the password never crosses the network in clear text.
func (c *Config) Validate() error {
	// ref: c41d0bed7279
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(c.URL), "/"))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" {
		return fmt.Errorf("%w: url must look like https://10.0.0.5", ErrInvalid)
	}
	c.URL, c.Username = u.String(), strings.TrimSpace(c.Username)
	if c.Username == "" || c.Password == "" {
		return fmt.Errorf("%w: user name and password are required", ErrInvalid)
	}
	c.Fingerprint = tlspin.Normalize(c.Fingerprint)
	if !tlspin.Valid(c.Fingerprint) {
		return fmt.Errorf("%w: fingerprint must be a SHA-256 fingerprint", ErrInvalid)
	}
	return nil
}

// Client talks to one BMC.
type Client struct {
	cfg Config
	hc  *http.Client
}

// New returns a client with the given request timeout.
func New(cfg Config, timeout time.Duration) *Client {
	return &Client{cfg: cfg, hc: &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{TLSClientConfig: tlspin.Config(cfg.Fingerprint)},
		// A redirect would carry the password somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type link struct {
	ID string `json:"@odata.id"`
}

type collection struct {
	Members []link `json:"Members"`
}

// do follows only paths under /redfish/, so a BMC cannot send the login elsewhere.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	if !strings.HasPrefix(path, "/redfish/") {
		return fmt.Errorf("%w: unexpected link %q", ErrUnsupported, path)
	}
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("redfish: encode: %w", err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.URL+path, rdr)
	if err != nil {
		return fmt.Errorf("redfish: build request: %w", err)
	}
	req.SetBasicAuth(c.cfg.Username, c.cfg.Password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("redfish: request: %w", tlspin.Explain(err))
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return ErrUnauthorized
	case res.StatusCode >= 300:
		return &APIError{Status: res.StatusCode}
	case out == nil:
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(out); err != nil {
		return fmt.Errorf("redfish: unreadable answer: %w", err)
	}
	return nil
}

func (c *Client) first(ctx context.Context, path string) (string, error) {
	var col collection
	if err := c.do(ctx, http.MethodGet, path, nil, &col); err != nil {
		return "", err
	}
	if len(col.Members) == 0 {
		return "", ErrUnsupported
	}
	return col.Members[0].ID, nil
}

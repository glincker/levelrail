// Package unraid reads array, disk, parity and share state from the Unraid GraphQL API.
package unraid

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

// Config is one connection, stored as one secret.
type Config struct {
	URL    string `json:"url"`
	APIKey string `json:"api_key"`
	// Fingerprint pins a self signed certificate (SHA-256, hex).
	Fingerprint string `json:"fingerprint,omitempty"`
}

// ErrInvalid marks bad input.
var ErrInvalid = errors.New("unraid: invalid input")

// ErrUnauthorized means the API key was refused.
var ErrUnauthorized = errors.New("unraid: the API key was refused")

// APIError is a GraphQL error answered by Unraid.
type APIError struct{ Message string }

func (e *APIError) Error() string { return "unraid: " + e.Message }

// Validate normalizes c in place. Only https, so the key never crosses the network in clear text.
func (c *Config) Validate() error {
	// ref: ed9b6193ede7
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(c.URL), "/"))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" {
		return fmt.Errorf("%w: url must look like https://tower.local", ErrInvalid)
	}
	c.URL, c.APIKey = u.String(), strings.TrimSpace(c.APIKey)
	if c.APIKey == "" || strings.ContainsAny(c.APIKey, " \r\n") {
		return fmt.Errorf("%w: api key is required", ErrInvalid)
	}
	c.Fingerprint = tlspin.Normalize(c.Fingerprint)
	if !tlspin.Valid(c.Fingerprint) {
		return fmt.Errorf("%w: fingerprint must be a SHA-256 fingerprint", ErrInvalid)
	}
	return nil
}

// Disk is one array, parity or cache disk.
type Disk struct {
	Role   string `json:"role"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Temp   *int   `json:"temp,omitempty"`
}

// Parity is the last or running parity check.
type Parity struct {
	Status   string `json:"status"`
	Errors   *int   `json:"errors,omitempty"`
	Progress *int   `json:"progress,omitempty"`
}

// Share is one user share, sizes in kilobytes.
type Share struct {
	Name string      `json:"name"`
	Free json.Number `json:"free,omitempty"`
	Used json.Number `json:"used,omitempty"`
}

// Status is what the server reports.
type Status struct {
	State    string   `json:"state"`
	TotalKB  string   `json:"total_kb"`
	UsedKB   string   `json:"used_kb"`
	Disks    []Disk   `json:"disks"`
	Parity   Parity   `json:"parity"`
	Shares   []Share  `json:"shares"`
	Problems []string `json:"problems"`
}

const statusQuery = `query { array { state capacity { kilobytes { free used total } } parities { name status temp } disks { name status temp } caches { name status temp } parityCheckStatus { status errors progress } } shares { name free used } }`

// Read queries the array, parity and shares.
func Read(ctx context.Context, cfg Config, timeout time.Duration) (Status, error) {
	body, err := json.Marshal(map[string]string{"query": statusQuery})
	if err != nil {
		return Status{}, fmt.Errorf("unraid: encode query: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL+"/graphql", bytes.NewReader(body))
	if err != nil {
		return Status{}, fmt.Errorf("unraid: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", cfg.APIKey)
	hc := &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{TLSClientConfig: tlspin.Config(cfg.Fingerprint)},
		// A redirect would carry the key somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := hc.Do(req)
	if err != nil {
		return Status{}, fmt.Errorf("unraid: request: %w", tlspin.Explain(err))
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return Status{}, ErrUnauthorized
	case res.StatusCode != http.StatusOK:
		return Status{}, &APIError{Message: fmt.Sprintf("the server answered %d, is the API enabled", res.StatusCode)}
	}
	var env struct {
		Data struct {
			Array *struct {
				State    string `json:"state"`
				Capacity struct {
					Kilobytes struct {
						Used  string `json:"used"`
						Total string `json:"total"`
					} `json:"kilobytes"`
				} `json:"capacity"`
				Parities []Disk `json:"parities"`
				Disks    []Disk `json:"disks"`
				Caches   []Disk `json:"caches"`
				Parity   Parity `json:"parityCheckStatus"`
			} `json:"array"`
			Shares []Share `json:"shares"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&env); err != nil {
		return Status{}, fmt.Errorf("unraid: unreadable answer: %w", err)
	}
	a := env.Data.Array
	if a == nil {
		msg := "no array in the answer"
		if len(env.Errors) > 0 {
			msg = env.Errors[0].Message
		}
		return Status{}, &APIError{Message: msg}
	}
	out := Status{State: a.State, TotalKB: a.Capacity.Kilobytes.Total, UsedKB: a.Capacity.Kilobytes.Used,
		Disks: []Disk{}, Parity: a.Parity, Shares: env.Data.Shares}
	if out.Shares == nil {
		out.Shares = []Share{}
	}
	for _, g := range []struct {
		role  string
		disks []Disk
	}{{"parity", a.Parities}, {"data", a.Disks}, {"cache", a.Caches}} {
		for _, d := range g.disks {
			d.Role = g.role
			out.Disks = append(out.Disks, d)
		}
	}
	out.Problems = problems(out)
	return out, nil
}

// problems names what an owner should act on.
func problems(s Status) []string {
	out := []string{}
	if s.State != "STARTED" {
		out = append(out, "array is "+s.State)
	}
	for _, d := range s.Disks {
		if d.Status != "" && d.Status != "DISK_OK" && d.Status != "DISK_NP" {
			out = append(out, "disk "+d.Name+" is "+d.Status)
		}
	}
	if strings.EqualFold(s.Parity.Status, "failed") {
		out = append(out, "the last parity check failed")
	}
	if s.Parity.Errors != nil && *s.Parity.Errors > 0 {
		out = append(out, fmt.Sprintf("parity check found %d errors", *s.Parity.Errors))
	}
	return out
}

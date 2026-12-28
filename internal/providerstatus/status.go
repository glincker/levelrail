// Package providerstatus reads public status pages of the providers in use.
package providerstatus

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Providers with a public Statuspage feed.
const (
	GitHub       = "github"
	Cloudflare   = "cloudflare"
	DigitalOcean = "digitalocean"
)

const (
	indicatorNone = "none"
	maxBody       = 64 << 10
	cacheFor      = 5 * time.Minute
)

var feeds = map[string]string{
	GitHub:       "https://www.githubstatus.com/api/v2/status.json",
	Cloudflare:   "https://www.cloudflarestatus.com/api/v2/status.json",
	DigitalOcean: "https://status.digitalocean.com/api/v2/status.json",
}

var pages = map[string]string{
	GitHub:       "https://www.githubstatus.com",
	Cloudflare:   "https://www.cloudflarestatus.com",
	DigitalOcean: "https://status.digitalocean.com",
}

// Status is one provider with a reported problem or not.
type Status struct {
	Provider, Indicator, Description, URL string
}

// Degraded reports that the provider announces a problem.
func (s Status) Degraded() bool { return s.Indicator != "" && s.Indicator != indicatorNone }

type entry struct {
	at     time.Time
	status Status
}

// Checker fetches and caches the feeds. A feed that cannot be read is left out.
type Checker struct {
	Client *http.Client
	// Feeds overrides the built-in addresses, for tests.
	Feeds map[string]string

	mu    sync.Mutex
	cache map[string]entry
}

// Check returns the status of each known provider asked for.
func (c *Checker) Check(ctx context.Context, providers []string) []Status {
	// ref: 0e2030a38b03
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cache == nil {
		c.cache = map[string]entry{}
	}
	urls := c.Feeds
	if urls == nil {
		urls = feeds
	}
	out := []Status{}
	sorted := slices.Clone(providers)
	slices.Sort(sorted)
	for _, p := range slices.Compact(sorted) {
		url, known := urls[p]
		if !known {
			continue
		}
		e, ok := c.cache[p]
		if !ok || time.Since(e.at) >= cacheFor {
			s, err := c.fetch(ctx, p, url)
			// A failure is cached too, so an offline host is not asked on every page load.
			if err != nil {
				s = Status{}
			}
			e = entry{at: time.Now(), status: s}
			c.cache[p] = e
		}
		if e.status.Provider != "" {
			out = append(out, e.status)
		}
	}
	return out
}

func (c *Checker) fetch(ctx context.Context, provider, url string) (Status, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Status{}, err
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return Status{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return Status{}, fmt.Errorf("providerstatus: %s: status %d", provider, res.StatusCode)
	}
	var body struct {
		Status struct {
			Indicator   string `json:"indicator"`
			Description string `json:"description"`
		} `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&body); err != nil {
		return Status{}, fmt.Errorf("providerstatus: %s: %w", provider, err)
	}
	return Status{Provider: provider, Indicator: body.Status.Indicator, Description: body.Status.Description, URL: pages[provider]}, nil
}

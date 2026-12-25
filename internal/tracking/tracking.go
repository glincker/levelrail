// Package tracking talks to error tracking and analytics servers: it checks a key, finds or creates the
// project of an app, reads the variables the app needs and records each deploy.
package tracking

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// Provider keys.
const (
	Sentry    = "sentry"
	GlitchTip = "glitchtip"
	PostHog   = "posthog"
	Grafana   = "grafana"
)

// Info describes what a provider can do.
type Info struct {
	Key            string
	Name           string
	DefaultBaseURL string
	KeyURL         string
	Scopes         string
	// Projects is false for a provider that only records deploys.
	Projects bool
	// Errors is true when new errors after a deploy can be counted.
	Errors bool
	Beta   bool
}

// Catalog lists every provider that can be connected.
var Catalog = []Info{
	{Key: Sentry, Name: "Sentry", DefaultBaseURL: "https://sentry.io", KeyURL: "https://sentry.io/settings/account/api/auth-tokens/", Scopes: "org:read, project:read, project:write, project:releases, event:read", Projects: true, Errors: true, Beta: true},
	{Key: GlitchTip, Name: "GlitchTip", DefaultBaseURL: "https://app.glitchtip.com", KeyURL: "https://app.glitchtip.com/profile/auth-tokens", Scopes: "org:read, project:read, project:write, project:releases, event:read", Projects: true, Errors: true},
	{Key: PostHog, Name: "PostHog", DefaultBaseURL: "https://us.posthog.com", KeyURL: "https://us.posthog.com/settings/user-api-keys", Scopes: "project:read, project:write, annotation:write", Projects: true, Beta: true},
	{Key: Grafana, Name: "Grafana", KeyURL: "https://grafana.com/docs/grafana/latest/administration/service-accounts/", Scopes: "annotations:read, annotations:create"},
}

// Lookup returns the catalog entry for key.
func Lookup(key string) (Info, bool) {
	// ref: 618798e6de11
	for _, i := range Catalog {
		if i.Key == key {
			return i, true
		}
	}
	return Info{}, false
}

// Errors a caller can show as they are. None carries a key or a response body.
var (
	ErrBaseURL      = errors.New("the server address must be a plain https URL without credentials, a query or a fragment")
	ErrUnauthorized = errors.New("the server refused the API key: check that it is valid and has the listed scopes")
	ErrNotFound     = errors.New("the server does not know this organization or project")
	ErrOrgRequired  = errors.New("the API key can see no organization or more than one: name the organization")
	ErrTeamRequired = errors.New("the organization has no team to create the project in")
	ErrNoKey        = errors.New("the project has no active client key")
	ErrUnsupported  = errors.New("this provider does not support that")
	ErrPlainHTTP    = errors.New("plain http is only allowed to a private or loopback address: use https for this server")
	// ErrUnavailable matches a server that cannot be reached, fails or asks to slow down, as opposed to one that refuses.
	ErrUnavailable = errors.New("the server is not available")
)

// Message is the text of err that is safe and useful to show.
func Message(err error) string {
	switch {
	case errors.Is(err, trafficpolicy.ErrBlockedTarget):
		return "the server address is private or internal: allow it with the runtime setting tracking.allow_private_networks; metadata and link-local addresses are always refused"
	case errors.Is(err, ErrUnauthorized):
		return ErrUnauthorized.Error()
	case errors.Is(err, ErrNotFound):
		return ErrNotFound.Error()
	}
	return err.Error()
}

// Project is one project on the server.
type Project struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// Release is one finished deploy.
type Release struct {
	Version     string
	CommitSHA   string
	App         string
	Environment string
	FinishedAt  time.Time
}

// Issue is one error group; only what the count needs is kept.
type Issue struct {
	Title     string
	FirstSeen time.Time
}

// Provider is one connected server.
type Provider interface {
	// Check proves the key works and returns the organization it resolves to.
	Check(ctx context.Context) (org string, err error)
	Projects(ctx context.Context) ([]Project, error)
	Project(ctx context.Context, ref string) (Project, error)
	CreateProject(ctx context.Context, name string) (Project, error)
	// Env returns the variables the app's SDK reads for project p.
	Env(ctx context.Context, p Project) (map[string]string, error)
	MarkRelease(ctx context.Context, p Project, r Release) error
	// NewIssues returns the most recently first seen error groups, newest first.
	NewIssues(ctx context.Context, p Project) ([]Issue, error)
	// SendTest delivers one harmless event the way the app would.
	SendTest(ctx context.Context, p Project) error
}

// New builds the provider named by key.
func New(key, baseURL, org, team, apiKey string, opts ClientOptions) (Provider, error) {
	base, err := ParseBaseURL(baseURL, opts.Guard.AllowPrivate)
	if err != nil {
		return nil, err
	}
	c := newClient(base, apiKey, opts)
	switch key {
	case Sentry, GlitchTip:
		return &sentryProvider{c: c, org: org, team: team, glitchtip: key == GlitchTip}, nil
	case PostHog:
		return &posthogProvider{c: c}, nil
	case Grafana:
		return &grafanaProvider{c: c}, nil
	}
	return nil, ErrUnsupported
}

// ParseBaseURL normalizes a server address. Plain http is accepted only when private networks are allowed,
// and the client then refuses to dial a public address with it, so the key never crosses the internet in the clear.
func ParseBaseURL(raw string, allowHTTP bool) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
		return "", ErrBaseURL
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !allowHTTP) {
		return "", ErrBaseURL
	}
	return u.String(), nil
}

// CountNew counts issues first seen in [from, to), leaving out our own test events. A zero to means until now.
func CountNew(issues []Issue, from, to time.Time) int {
	n := 0
	for _, i := range issues {
		if i.Title == TestEventMessage || i.FirstSeen.Before(from) || (!to.IsZero() && !i.FirstSeen.Before(to)) {
			continue
		}
		n++
	}
	return n
}

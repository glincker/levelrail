package tracking

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TestEventMessage is the title of the event that proves delivery.
const TestEventMessage = "Connection test: this app can send events"

// sentryProvider speaks the /api/0/ API that Sentry and GlitchTip share.
type sentryProvider struct {
	c         *client
	org       string
	team      string
	glitchtip bool
}

type sentrySlug struct {
	Slug string `json:"slug"`
}

type sentryProject struct {
	ID   json.RawMessage `json:"id"`
	Slug string          `json:"slug"`
	Name string          `json:"name"`
}

func (s *sentryProvider) orgPath(parts ...string) string {
	// ref: 43c0fa3538be
	return "/api/0/organizations/" + joinPath(append([]string{s.org}, parts...))
}

func joinPath(parts []string) string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = url.PathEscape(p)
	}
	return strings.Join(out, "/") + "/"
}

func (s *sentryProvider) project(p sentryProject) Project {
	id := strings.Trim(string(p.ID), `"`)
	page := s.c.base + "/organizations/" + url.PathEscape(s.org) + "/issues/?project=" + url.QueryEscape(id)
	if s.glitchtip {
		page = s.c.base + "/" + url.PathEscape(s.org) + "/issues?project=" + url.QueryEscape(id)
	}
	return Project{ID: id, Slug: p.Slug, Name: p.Name, URL: page}
}

func (s *sentryProvider) Check(ctx context.Context) (string, error) {
	if s.org == "" {
		var orgs []sentrySlug
		if err := s.c.call(ctx, http.MethodGet, "/api/0/organizations/", nil, &orgs); err != nil {
			return "", err
		}
		if len(orgs) != 1 || orgs[0].Slug == "" {
			return "", ErrOrgRequired
		}
		s.org = orgs[0].Slug
	}
	if _, err := s.Projects(ctx); err != nil {
		return "", err
	}
	return s.org, nil
}

func (s *sentryProvider) Projects(ctx context.Context) ([]Project, error) {
	var list []sentryProject
	if err := s.c.call(ctx, http.MethodGet, s.orgPath("projects")+"?per_page=100", nil, &list); err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(list))
	for _, p := range list {
		out = append(out, s.project(p))
	}
	return out, nil
}

func (s *sentryProvider) Project(ctx context.Context, ref string) (Project, error) {
	var p sentryProject
	if err := s.c.call(ctx, http.MethodGet, "/api/0/projects/"+joinPath([]string{s.org, ref}), nil, &p); err != nil {
		return Project{}, err
	}
	return s.project(p), nil
}

func (s *sentryProvider) CreateProject(ctx context.Context, name string) (Project, error) {
	team := s.team
	if team == "" {
		var teams []sentrySlug
		if err := s.c.call(ctx, http.MethodGet, s.orgPath("teams"), nil, &teams); err != nil {
			return Project{}, err
		}
		if len(teams) == 0 {
			return Project{}, ErrTeamRequired
		}
		team = teams[0].Slug
	}
	// No slug is sent, so the server picks a free one instead of handing back another app's project.
	var p sentryProject
	if err := s.c.call(ctx, http.MethodPost, "/api/0/teams/"+joinPath([]string{s.org, team, "projects"}), map[string]string{"name": name}, &p); err != nil {
		return Project{}, err
	}
	return s.project(p), nil
}

func (s *sentryProvider) dsn(ctx context.Context, p Project) (string, error) {
	var keys []struct {
		IsActive *bool `json:"isActive"`
		DSN      struct {
			Public string `json:"public"`
		} `json:"dsn"`
	}
	if err := s.c.call(ctx, http.MethodGet, "/api/0/projects/"+joinPath([]string{s.org, p.Slug, "keys"}), nil, &keys); err != nil {
		return "", err
	}
	for _, k := range keys {
		if k.DSN.Public != "" && (k.IsActive == nil || *k.IsActive) {
			return k.DSN.Public, nil
		}
	}
	return "", ErrNoKey
}

func (s *sentryProvider) Env(ctx context.Context, p Project) (map[string]string, error) {
	dsn, err := s.dsn(ctx, p)
	if err != nil {
		return nil, err
	}
	return map[string]string{"SENTRY_DSN": dsn}, nil
}

func (s *sentryProvider) MarkRelease(ctx context.Context, p Project, r Release) error {
	at := r.FinishedAt.UTC().Format(time.RFC3339)
	release := map[string]any{"version": r.Version, "projects": []string{p.Slug}, "dateReleased": at}
	if r.CommitSHA != "" {
		// Only the commit id leaves; messages and authors stay here.
		release["commits"] = []map[string]string{{"id": r.CommitSHA}}
	}
	if err := s.c.call(ctx, http.MethodPost, s.orgPath("releases"), release, nil); err != nil {
		return err
	}
	err := s.c.call(ctx, http.MethodPost, s.orgPath("releases", r.Version, "deploys"), map[string]string{
		"environment": r.Environment, "name": r.App, "dateFinished": at,
	}, nil)
	// Older GlitchTip releases have no deploys; the release itself is recorded.
	if s.glitchtip && errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (s *sentryProvider) NewIssues(ctx context.Context, p Project) ([]Issue, error) {
	sort := "new"
	if s.glitchtip {
		sort = "-first_seen"
	}
	q := url.Values{"project": {p.ID}, "query": {"is:unresolved"}, "sort": {sort}, "limit": {"100"}}
	var list []struct {
		Title     string    `json:"title"`
		FirstSeen time.Time `json:"firstSeen"`
	}
	if err := s.c.call(ctx, http.MethodGet, s.orgPath("issues")+"?"+q.Encode(), nil, &list); err != nil {
		return nil, err
	}
	out := make([]Issue, 0, len(list))
	for _, i := range list {
		out = append(out, Issue{Title: i.Title, FirstSeen: i.FirstSeen})
	}
	return out, nil
}

// SendTest posts an envelope to the project's own ingest address with its public key, exactly as an SDK does.
func (s *sentryProvider) SendTest(ctx context.Context, p Project) error {
	dsn, err := s.dsn(ctx, p)
	if err != nil {
		return err
	}
	target, public, err := envelopeTarget(dsn)
	if err != nil {
		return err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, line := range []any{
		map[string]string{"event_id": hex.EncodeToString(raw), "sent_at": now},
		map[string]string{"type": "event"},
		map[string]string{"event_id": hex.EncodeToString(raw), "timestamp": now, "platform": "other", "level": "info", "message": TestEventMessage},
	} {
		if err := enc.Encode(line); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, &buf)
	if err != nil {
		return ErrNoKey
	}
	req.Header.Set("Content-Type", "application/x-sentry-envelope")
	req.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_client=connection-test/1.0, sentry_key="+public)
	return s.c.do(req, nil)
}

func envelopeTarget(dsn string) (target, public string, err error) {
	u, err := url.Parse(dsn)
	if err != nil || u.User == nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", ErrNoKey
	}
	dir, project, ok := cutLast(u.Path)
	if !ok || project == "" {
		return "", "", ErrNoKey
	}
	return u.Scheme + "://" + u.Host + dir + "/api/" + url.PathEscape(project) + "/envelope/", u.User.Username(), nil
}

func cutLast(p string) (dir, last string, ok bool) {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return "", "", false
	}
	return p[:i], p[i+1:], true
}

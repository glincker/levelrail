package tracking

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type posthogProvider struct{ c *client }

type posthogProject struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	APIToken string `json:"api_token"`
}

const posthogProjects = "/api/organizations/@current/projects/"

func (p *posthogProvider) project(v posthogProject) Project {
	// ref: a6571f420a0a
	id := strconv.FormatInt(v.ID, 10)
	return Project{ID: id, Slug: id, Name: v.Name, URL: p.c.base + "/project/" + id}
}

func (p *posthogProvider) Check(ctx context.Context) (string, error) {
	_, err := p.Projects(ctx)
	return "", err
}

func (p *posthogProvider) Projects(ctx context.Context) ([]Project, error) {
	var page struct {
		Results []posthogProject `json:"results"`
	}
	if err := p.c.call(ctx, http.MethodGet, posthogProjects+"?limit=100", nil, &page); err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(page.Results))
	for _, v := range page.Results {
		out = append(out, p.project(v))
	}
	return out, nil
}

func (p *posthogProvider) get(ctx context.Context, ref string) (posthogProject, error) {
	var v posthogProject
	err := p.c.call(ctx, http.MethodGet, posthogProjects+url.PathEscape(ref)+"/", nil, &v)
	return v, err
}

func (p *posthogProvider) Project(ctx context.Context, ref string) (Project, error) {
	v, err := p.get(ctx, ref)
	if err != nil {
		return Project{}, err
	}
	return p.project(v), nil
}

func (p *posthogProvider) CreateProject(ctx context.Context, name string) (Project, error) {
	var v posthogProject
	if err := p.c.call(ctx, http.MethodPost, posthogProjects, map[string]string{"name": name}, &v); err != nil {
		return Project{}, err
	}
	return p.project(v), nil
}

// ingestURL maps the cloud app address to its event address; a self hosted server uses one address for both.
func (p *posthogProvider) ingestURL() string {
	for _, region := range []string{"us", "eu"} {
		if strings.EqualFold(p.c.base, "https://"+region+".posthog.com") {
			return "https://" + region + ".i.posthog.com"
		}
	}
	return p.c.base
}

func (p *posthogProvider) Env(ctx context.Context, pr Project) (map[string]string, error) {
	v, err := p.get(ctx, pr.ID)
	if err != nil {
		return nil, err
	}
	if v.APIToken == "" {
		return nil, ErrNoKey
	}
	return map[string]string{"NEXT_PUBLIC_POSTHOG_KEY": v.APIToken, "NEXT_PUBLIC_POSTHOG_HOST": p.ingestURL()}, nil
}

func (p *posthogProvider) MarkRelease(ctx context.Context, pr Project, r Release) error {
	return p.c.call(ctx, http.MethodPost, "/api/projects/"+url.PathEscape(pr.ID)+"/annotations/", map[string]string{
		"content": deployText(r), "date_marker": r.FinishedAt.UTC().Format(time.RFC3339), "scope": "project",
	}, nil)
}

func (p *posthogProvider) NewIssues(context.Context, Project) ([]Issue, error) {
	return nil, ErrUnsupported
}

func (p *posthogProvider) SendTest(ctx context.Context, pr Project) error {
	v, err := p.get(ctx, pr.ID)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"api_key": v.APIToken, "event": "connection test", "distinct_id": "connection-test"})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.ingestURL()+"/i/v0/e/", bytes.NewReader(body))
	if err != nil {
		return ErrBaseURL
	}
	req.Header.Set("Content-Type", "application/json")
	return p.c.do(req, nil)
}

func deployText(r Release) string {
	return "Deployed " + r.App + " " + shortVersion(r.Version) + " to " + r.Environment
}

func shortVersion(v string) string {
	if len(v) > 12 {
		return v[:12]
	}
	return v
}

package tracking

import (
	"context"
	"net/http"
)

// grafanaProvider only records deploys, as organization annotations any dashboard can show.
type grafanaProvider struct{ c *client }

func (g *grafanaProvider) Check(ctx context.Context) (string, error) {
	// ref: d6efa217b7ca
	return "", g.c.call(ctx, http.MethodGet, "/api/annotations?limit=1", nil, nil)
}

func (g *grafanaProvider) Projects(context.Context) ([]Project, error) { return nil, ErrUnsupported }

func (g *grafanaProvider) Project(context.Context, string) (Project, error) {
	return Project{}, ErrUnsupported
}

func (g *grafanaProvider) CreateProject(context.Context, string) (Project, error) {
	return Project{}, ErrUnsupported
}

func (g *grafanaProvider) Env(context.Context, Project) (map[string]string, error) {
	return nil, ErrUnsupported
}

func (g *grafanaProvider) MarkRelease(ctx context.Context, _ Project, r Release) error {
	return g.c.call(ctx, http.MethodPost, "/api/annotations", map[string]any{
		"time": r.FinishedAt.UnixMilli(), "tags": []string{"deploy", "app:" + r.App, "environment:" + r.Environment}, "text": deployText(r),
	}, nil)
}

func (g *grafanaProvider) NewIssues(context.Context, Project) ([]Issue, error) {
	return nil, ErrUnsupported
}

func (g *grafanaProvider) SendTest(context.Context, Project) error { return ErrUnsupported }

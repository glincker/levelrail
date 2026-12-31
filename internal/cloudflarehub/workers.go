package cloudflarehub

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
)

// DeploymentListMax is how many deployments a list answers, newest first.
const DeploymentListMax = 50

// Page sizes the Pages API accepts; larger values answer 400 "Invalid list options".
const (
	pagesProjectsPerPage    = 10
	pagesDeploymentsPerPage = 25
)

// ErrDeploymentNotFound means the named deployment is not one of the script or project.
var ErrDeploymentNotFound = errors.New("no such deployment")

// ErrDeploymentActive means the rollback target is already the live deployment.
var ErrDeploymentActive = errors.New("that deployment is already active")

// ErrNotProduction means a Pages rollback was asked for a preview deployment.
var ErrNotProduction = errors.New("only a production deployment can be rolled back to")

// WorkerRoute is one route pattern bound to a script.
type WorkerRoute struct {
	ID      string `json:"id"`
	Pattern string `json:"pattern"`
	ZoneID  string `json:"zone_id"`
}

// WorkerDomain is one custom domain bound to a script.
type WorkerDomain struct {
	ID       string `json:"id"`
	Hostname string `json:"hostname"`
	ZoneID   string `json:"zone_id"`
}

// WorkerDeployment is one deployment of a script, or the summary of the latest.
type WorkerDeployment struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	Author    string `json:"author"`
	Message   string `json:"message"`
	Active    bool   `json:"active"`

	versions []cfWorkerVersion
}

// Worker is one script with its bindings.
type Worker struct {
	Name       string
	ModifiedAt string
	UsageModel string
	Routes     []WorkerRoute
	Domains    []WorkerDomain
	Latest     *WorkerDeployment
}

// PagesDeployment is one deployment of a Pages project.
type PagesDeployment struct {
	ID        string `json:"id"`
	Env       string `json:"env"`
	Branch    string `json:"branch"`
	Commit    string `json:"commit"`
	Message   string `json:"message"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	URL       string `json:"url"`
	Active    bool   `json:"active"`
}

// PagesProject is one Pages project.
type PagesProject struct {
	Name             string
	Subdomain        string
	ProductionBranch string
	Domains          []string
	Latest           *PagesDeployment
	CanonicalID      string
}

// WorkersClient runs Workers and Pages calls for one account.
type WorkersClient struct {
	C         *Console
	AccountID string
}

func (w *WorkersClient) check() error {
	// ref: b75366e89160
	if w.AccountID == "" {
		return errors.New(AccountUnknownMessage(nil))
	}
	return nil
}

func (w *WorkersClient) acct(tail string) string {
	return "/accounts/" + url.PathEscape(w.AccountID) + tail
}

type cfWorkerVersion struct {
	VersionID  string  `json:"version_id"`
	Percentage float64 `json:"percentage"`
}

type cfWorkerDeployment struct {
	ID          string            `json:"id"`
	CreatedOn   string            `json:"created_on"`
	AuthorEmail string            `json:"author_email"`
	Annotations map[string]any    `json:"annotations"`
	Versions    []cfWorkerVersion `json:"versions"`
}

func toWorkerDeployment(d cfWorkerDeployment) WorkerDeployment {
	msg, _ := d.Annotations["workers/message"].(string)
	return WorkerDeployment{ID: d.ID, CreatedAt: d.CreatedOn, Author: d.AuthorEmail, Message: msg, versions: d.Versions}
}

// Deployments lists a script's deployments, newest first. The first one is the live one.
func (w *WorkersClient) Deployments(ctx context.Context, script string) ([]WorkerDeployment, error) {
	if err := w.check(); err != nil {
		return nil, err
	}
	var res struct {
		Deployments []cfWorkerDeployment `json:"deployments"`
	}
	if err := w.C.Do(ctx, http.MethodGet, w.acct("/workers/scripts/"+url.PathEscape(script)+"/deployments"), nil, nil, &res); err != nil {
		return nil, err
	}
	sort.SliceStable(res.Deployments, func(i, j int) bool { return newerFirst(res.Deployments[i].CreatedOn, res.Deployments[j].CreatedOn) })
	out := make([]WorkerDeployment, 0, len(res.Deployments))
	for i, d := range res.Deployments {
		wd := toWorkerDeployment(d)
		wd.Active = i == 0
		out = append(out, wd)
	}
	return out, nil
}

// Rollback makes a new deployment that carries the versions of an earlier one.
func (w *WorkersClient) Rollback(ctx context.Context, script string, target WorkerDeployment) error {
	if err := w.check(); err != nil {
		return err
	}
	body := map[string]any{
		"strategy":    "percentage",
		"versions":    target.versions,
		"annotations": map[string]string{"workers/message": "Rollback to " + target.ID},
	}
	return w.C.Do(ctx, http.MethodPost, w.acct("/workers/scripts/"+url.PathEscape(script)+"/deployments"), nil, body, nil)
}

// Workers lists scripts with their domains, routes and latest deployment. Routes and the latest
// deployment are best effort: a token that cannot read them still lists the scripts.
func (w *WorkersClient) Workers(ctx context.Context, limit int) ([]Worker, error) {
	if err := w.check(); err != nil {
		return nil, err
	}
	var scripts []struct {
		ID         string `json:"id"`
		ModifiedOn string `json:"modified_on"`
		UsageModel string `json:"usage_model"`
	}
	if err := w.C.Do(ctx, http.MethodGet, w.acct("/workers/scripts"), nil, nil, &scripts); err != nil {
		return nil, err
	}
	sort.Slice(scripts, func(i, j int) bool { return scripts[i].ID < scripts[j].ID })
	routes, domains, err := w.bindings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Worker, 0, len(scripts))
	for i, s := range scripts {
		wk := Worker{Name: s.ID, ModifiedAt: s.ModifiedOn, UsageModel: s.UsageModel, Routes: []WorkerRoute{}, Domains: []WorkerDomain{}}
		if r := routes[s.ID]; r != nil {
			wk.Routes = r
		}
		if d := domains[s.ID]; d != nil {
			wk.Domains = d
		}
		if i < limit {
			if ds, err := w.Deployments(ctx, s.ID); err == nil && len(ds) > 0 {
				wk.Latest = &ds[0]
			} else if errors.Is(err, ErrRateLimited) || errors.Is(err, ErrNotConnected) {
				return nil, err
			}
		}
		out = append(out, wk)
	}
	return out, nil
}

// bindings reads custom domains (account wide) and routes (per zone), keyed by script name.
func (w *WorkersClient) bindings(ctx context.Context) (map[string][]WorkerRoute, map[string][]WorkerDomain, error) {
	routes := map[string][]WorkerRoute{}
	domains := map[string][]WorkerDomain{}
	var doms []struct {
		ID       string `json:"id"`
		Hostname string `json:"hostname"`
		Service  string `json:"service"`
		ZoneID   string `json:"zone_id"`
	}
	if err := w.C.Do(ctx, http.MethodGet, w.acct("/workers/domains"), nil, nil, &doms); err == nil {
		for _, d := range doms {
			domains[d.Service] = append(domains[d.Service], WorkerDomain{ID: d.ID, Hostname: d.Hostname, ZoneID: d.ZoneID})
		}
	} else if errors.Is(err, ErrRateLimited) {
		return nil, nil, err
	}
	zones, err := ListAll[struct {
		ID string `json:"id"`
	}](ctx, w.C, "/zones", nil)
	if errors.Is(err, ErrRateLimited) {
		return nil, nil, err
	}
	if err != nil {
		return routes, domains, nil
	}
	for _, z := range zones {
		var rs []struct {
			ID      string `json:"id"`
			Pattern string `json:"pattern"`
			Script  string `json:"script"`
		}
		if err := w.C.Do(ctx, http.MethodGet, "/zones/"+url.PathEscape(z.ID)+"/workers/routes", nil, nil, &rs); err != nil {
			if errors.Is(err, ErrRateLimited) {
				return nil, nil, err
			}
			continue
		}
		for _, r := range rs {
			if r.Script != "" {
				routes[r.Script] = append(routes[r.Script], WorkerRoute{ID: r.ID, Pattern: r.Pattern, ZoneID: z.ID})
			}
		}
	}
	return routes, domains, nil
}

type cfPagesDeployment struct {
	ID          string `json:"id"`
	Environment string `json:"environment"`
	CreatedOn   string `json:"created_on"`
	URL         string `json:"url"`
	LatestStage struct {
		Status string `json:"status"`
	} `json:"latest_stage"`
	Trigger struct {
		Metadata struct {
			Branch        string `json:"branch"`
			CommitHash    string `json:"commit_hash"`
			CommitMessage string `json:"commit_message"`
		} `json:"metadata"`
	} `json:"deployment_trigger"`
}

func toPagesDeployment(d cfPagesDeployment) PagesDeployment {
	return PagesDeployment{ID: d.ID, Env: d.Environment, Branch: d.Trigger.Metadata.Branch, Commit: d.Trigger.Metadata.CommitHash,
		Message: d.Trigger.Metadata.CommitMessage, Status: d.LatestStage.Status, CreatedAt: d.CreatedOn, URL: d.URL}
}

type cfPagesProject struct {
	Name             string             `json:"name"`
	Subdomain        string             `json:"subdomain"`
	ProductionBranch string             `json:"production_branch"`
	Domains          []string           `json:"domains"`
	Latest           *cfPagesDeployment `json:"latest_deployment"`
	Canonical        *cfPagesDeployment `json:"canonical_deployment"`
}

func toPagesProject(p cfPagesProject) PagesProject {
	out := PagesProject{Name: p.Name, Subdomain: p.Subdomain, ProductionBranch: p.ProductionBranch, Domains: p.Domains}
	if out.Domains == nil {
		out.Domains = []string{}
	}
	if p.Latest != nil && p.Latest.ID != "" {
		d := toPagesDeployment(*p.Latest)
		out.Latest = &d
	}
	if p.Canonical != nil {
		out.CanonicalID = p.Canonical.ID
	}
	return out
}

// Pages lists every Pages project of the account.
func (w *WorkersClient) Pages(ctx context.Context) ([]PagesProject, error) {
	if err := w.check(); err != nil {
		return nil, err
	}
	// The Pages projects API rejects the shared per_page default with a 400.
	raw, err := ListAll[cfPagesProject](ctx, w.C, w.acct("/pages/projects"), url.Values{"per_page": {strconv.Itoa(pagesProjectsPerPage)}})
	if err != nil {
		return nil, err
	}
	out := make([]PagesProject, 0, len(raw))
	for _, p := range raw {
		out = append(out, toPagesProject(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Project reads one project, including which production deployment is live.
func (w *WorkersClient) Project(ctx context.Context, name string) (PagesProject, error) {
	if err := w.check(); err != nil {
		return PagesProject{}, err
	}
	var p cfPagesProject
	if err := w.C.Do(ctx, http.MethodGet, w.acct("/pages/projects/"+url.PathEscape(name)), nil, nil, &p); err != nil {
		return PagesProject{}, err
	}
	return toPagesProject(p), nil
}

// PagesDeployments lists a project's deployments, newest first. env is production, preview or empty for both.
func (w *WorkersClient) PagesDeployments(ctx context.Context, project, env string) ([]PagesDeployment, error) {
	proj, err := w.Project(ctx, project)
	if err != nil {
		return nil, err
	}
	q := url.Values{"per_page": {strconv.Itoa(pagesDeploymentsPerPage)}}
	if env != "" {
		q.Set("env", env)
	}
	var raw []cfPagesDeployment
	for page := 1; len(raw) < DeploymentListMax; page++ {
		q.Set("page", strconv.Itoa(page))
		var batch []cfPagesDeployment
		if err := w.C.Do(ctx, http.MethodGet, w.acct("/pages/projects/"+url.PathEscape(project)+"/deployments"), q, nil, &batch); err != nil {
			return nil, err
		}
		raw = append(raw, batch...)
		if len(batch) < pagesDeploymentsPerPage {
			break
		}
	}
	sort.SliceStable(raw, func(i, j int) bool { return newerFirst(raw[i].CreatedOn, raw[j].CreatedOn) })
	out := make([]PagesDeployment, 0, len(raw))
	for _, d := range raw {
		pd := toPagesDeployment(d)
		pd.Active = pd.Env == "production" && pd.ID == proj.CanonicalID && proj.CanonicalID != ""
		out = append(out, pd)
	}
	return out, nil
}

// PagesDeployment reads one deployment; a missing one is ErrDeploymentNotFound.
func (w *WorkersClient) PagesDeployment(ctx context.Context, project, id string) (PagesDeployment, error) {
	if err := w.check(); err != nil {
		return PagesDeployment{}, err
	}
	var d cfPagesDeployment
	err := w.C.Do(ctx, http.MethodGet, w.acct("/pages/projects/"+url.PathEscape(project)+"/deployments/"+url.PathEscape(id)), nil, nil, &d)
	if errors.Is(err, ErrNotFound) {
		return PagesDeployment{}, ErrDeploymentNotFound
	}
	if err != nil {
		return PagesDeployment{}, err
	}
	return toPagesDeployment(d), nil
}

// PagesRollback promotes an earlier production deployment back to live.
func (w *WorkersClient) PagesRollback(ctx context.Context, project, id string) error {
	if err := w.check(); err != nil {
		return err
	}
	return w.C.Do(ctx, http.MethodPost, w.acct("/pages/projects/"+url.PathEscape(project)+"/deployments/"+url.PathEscape(id)+"/rollback"), nil, nil, nil)
}

var deploymentIDRE = lazyre.New(`^(?:[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}|[0-9A-Fa-f]{1,64})$`)

// ValidDeploymentID reports whether id is a UUID or a short hex id, the two shapes Cloudflare issues.
func ValidDeploymentID(id string) bool {
	return deploymentIDRE.MatchString(id)
}

// newerFirst orders two timestamps newest first; unparseable values fall back to string order.
func newerFirst(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339Nano, a)
	tb, errB := time.Parse(time.RFC3339Nano, b)
	if errA != nil || errB != nil {
		return a > b
	}
	return ta.After(tb)
}

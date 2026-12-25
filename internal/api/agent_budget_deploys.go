package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// agentDeployCheck reports whether one request to a route that only sometimes deploys does deploy.
type agentDeployCheck func(rt *Router, ctx context.Context, r *http.Request) (bool, error)

// agentConditionalDeploys are routes whose query or body decides if they deploy, so a preview or an
// unrelated edit does not spend the cap. IaC and stack applies are counted on the calls they make.
var agentConditionalDeploys = map[string]agentDeployCheck{
	"PUT /api/v1/apps/{name}": (*Router).agentChangesImage,
	"POST /api/v1/apps/{name}/auto-update/check": func(_ *Router, _ context.Context, r *http.Request) (bool, error) {
		return r.URL.Query().Get("apply") == "true", nil
	},
	// Turning either on starts deploys later that no other request of the agent would count.
	"PUT /api/v1/apps/{name}/auto-update":             deploysWhen(func(b setImageAutoUpdateRequest) bool { return b.Enabled }),
	"PUT /api/v1/apps/{name}/base-image/auto-rebuild": deploysWhen(func(b setBaseAutoRequest) bool { return b.Enabled != nil && *b.Enabled }),
	"POST /api/v1/apps/import-bundle": func(_ *Router, _ context.Context, r *http.Request) (bool, error) {
		q := r.URL.Query()
		return q.Get("dry_run") != "true" && (q.Get("deploy") == "true" || q.Get("replace") == "true"), nil
	},
	"POST /api/v1/apps/bulk": deploysWhen(func(b bulkAppsRequest) bool {
		return !b.DryRun && (b.Action == bulkActionRedeploy || b.Action == bulkActionRollback || b.Action == bulkActionRebuildBase)
	}),
	"POST /api/v1/template-upgrades/bulk":                          deploysWhen(func(b templateUpgradeBulkRequest) bool { return b.DryRun != nil && !*b.DryRun }),
	"POST /api/v1/projects/{id}/deploy":                            deploysWhen(func(b projectDeployRequest) bool { return b.Apply }),
	"POST /api/v1/projects/{id}/rollback":                          deploysWhen(func(b projectDeployRequest) bool { return b.Apply }),
	"POST /api/v1/environments/{id}/promotions/{promotionId}/undo": deploysWhen(func(b promotionUndoRequest) bool { return !b.DryRun }),
	"POST /api/v1/imports/repo/apply": deploysWhen(func(b importApplyRequest) bool {
		return !b.DryRun && slices.ContainsFunc(b.Packages, func(p importApplyPackage) bool { return p.Deploy })
	}),
	"POST /api/v1/static-sites": deploysWhen(func(b createStaticSiteRequest) bool { return b.Deploy || b.SourceURL != "" }),

	"POST /api/v1/apps/{name}/pipelines/{pname}/runs":                            (*Router).agentStartsDeployPipeline,
	"POST /api/v1/apps/{name}/pipelines/{pname}/webhook/deliveries/{did}/replay": (*Router).agentStartsDeployPipeline,
	"POST /api/v1/projects/{id}/scoped-pipelines/{pname}/runs":                   (*Router).agentStartsDeployPipeline,
	"POST /api/v1/instance/pipelines/{pname}/runs":                               (*Router).agentStartsDeployPipeline,
	"POST /api/v1/apps/{name}/pipeline-runs/{id}/rerun":                          (*Router).agentRepeatsDeployRun,
	"POST /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/rerun":                (*Router).agentRepeatsDeployRun,
	"POST /api/v1/instance/pipeline-runs/{rid}/rerun":                            (*Router).agentRepeatsDeployRun,
	"POST /api/v1/apps/{name}/pipeline-runs/{id}/jobs/{key}/retry":               (*Router).agentRepeatsDeployRun,
	"POST /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/jobs/{key}/retry":     (*Router).agentRepeatsDeployRun,
	"POST /api/v1/instance/pipeline-runs/{rid}/jobs/{key}/retry":                 (*Router).agentRepeatsDeployRun,
	"POST /api/v1/apps/{name}/pipeline-runs/{id}/fixes/apply": func(rt *Router, ctx context.Context, r *http.Request) (bool, error) {
		var b applyPipelineFixRequest
		if !rt.peekJSONBody(ctx, r, &b) || !b.Rerun {
			return false, nil
		}
		return rt.agentRepeatsDeployRun(ctx, r)
	},
}

// agentRequestKind is agentActionKind plus the routes that need the request itself to tell.
func (rt *Router) agentRequestKind(ctx context.Context, req agentRequest, r *http.Request) (string, error) {
	if kind := agentActionKind(req); kind != "" || r == nil {
		return kind, nil
	}
	check, ok := agentConditionalDeploys[req.Pattern]
	if !ok {
		return "", nil
	}
	deploys, err := check(rt, ctx, r)
	if err != nil || !deploys {
		return "", err
	}
	return store.AgentActionDeploy, nil
}

// deploysWhen decodes the body into the handler's own request type, so both read it the same way.
func deploysWhen[T any](deploys func(T) bool) agentDeployCheck {
	return func(rt *Router, ctx context.Context, r *http.Request) (bool, error) {
		var body T
		return rt.peekJSONBody(ctx, r, &body) && deploys(body), nil
	}
}

// agentChangesImage is true when an app update sends an image other than the running one.
func (rt *Router) agentChangesImage(ctx context.Context, r *http.Request) (bool, error) {
	svc, err := rt.apps.GetDesiredService(ctx, r.PathValue("name"))
	if errors.Is(err, store.ErrServiceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("api: agent budget: load app: %w", err)
	}
	// Preset, so an omitted image reads as unchanged; a null one clears it and counts as a change.
	image := svc.Image
	body := struct {
		Image *string `json:"image"`
	}{Image: &image}
	valid := rt.peekJSONBody(ctx, r, &body)
	return valid && (body.Image == nil || *body.Image != svc.Image), nil
}

// pipelineOwnerOf is the owner key of a pipeline route. The gate runs before the scoped wrappers set it.
func pipelineOwnerOf(r *http.Request) string {
	switch path := routePath(r.Pattern); {
	case strings.HasPrefix(path, "/api/v1/projects/"):
		return store.ProjectPipelineOwner(r.PathValue("id"))
	case strings.HasPrefix(path, "/api/v1/instance/"):
		return store.InstancePipelineOwner()
	}
	return r.PathValue("name")
}

func pipelineDeploys(yaml string) bool {
	def, err := pipeline.Parse([]byte(yaml))
	if err != nil {
		return false // the handler refuses it too
	}
	for _, job := range def.Jobs {
		for _, s := range job.AllSteps() {
			switch s.Kind() {
			case pipeline.KindDeploy, pipeline.KindPromote, pipeline.KindRollback:
				return true
			}
		}
	}
	return false
}

// agentStartsDeployPipeline is true when the saved pipeline has a deploy, promote or rollback step.
func (rt *Router) agentStartsDeployPipeline(ctx context.Context, r *http.Request) (bool, error) {
	if rt.pipelineStore == nil {
		return false, nil
	}
	p, err := rt.pipelineStore.GetPipelineByName(ctx, pipelineOwnerOf(r), r.PathValue("pname"))
	if errors.Is(err, store.ErrPipelineNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("api: agent budget: load pipeline: %w", err)
	}
	return pipelineDeploys(p.YAML), nil
}

// agentRepeatsDeployRun checks the run's own definition and the pipeline as it is now, since a rerun uses
// the current one and a retry the recorded one.
func (rt *Router) agentRepeatsDeployRun(ctx context.Context, r *http.Request) (bool, error) {
	if rt.pipelineStore == nil {
		return false, nil
	}
	id := r.PathValue("rid")
	if id == "" {
		id = r.PathValue("id")
	}
	run, err := rt.pipelineStore.GetPipelineRun(ctx, id)
	if errors.Is(err, store.ErrPipelineRunNotFound) || (err == nil && run.AppName != pipelineOwnerOf(r)) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("api: agent budget: load pipeline run: %w", err)
	}
	if pipelineDeploys(run.Definition) {
		return true, nil
	}
	pipes, err := rt.pipelineStore.ListPipelines(ctx, run.AppName)
	if err != nil {
		return false, fmt.Errorf("api: agent budget: list pipelines: %w", err)
	}
	return slices.ContainsFunc(pipes, func(p store.Pipeline) bool { return p.ID == run.PipelineID && pipelineDeploys(p.YAML) }), nil
}

// peekJSONBody decodes the first JSON value and restores the body, read error included. An empty body is
// valid and leaves dst alone; false means the handler refuses the body anyway.
func (rt *Router) peekJSONBody(ctx context.Context, r *http.Request, dst any) bool {
	if r.Body == nil || r.Body == http.NoBody {
		return true
	}
	data, readErr := io.ReadAll(io.LimitReader(r.Body, rt.maxBodyBytes(ctx)+1))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(data), r.Body), r.Body}
	err := json.NewDecoder(bytes.NewReader(data)).Decode(dst)
	return err == nil || (readErr == nil && errors.Is(err, io.EOF))
}

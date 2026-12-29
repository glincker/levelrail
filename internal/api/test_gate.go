package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/appwizard"
	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

const (
	testGatePipeline = "test"
	testGateStore    = "store"
	testGatePR       = "pull_request"
	testGateOnly     = "gate"
)

// A base directory lands in a shell line, so only plain path characters pass.
var testGateDirRe = lazyre.New(`^[A-Za-z0-9._/-]*$`)

type testGateResource struct {
	Detected bool                `json:"detected"`
	Plan     *appwizard.TestPlan `json:"plan,omitempty"`
	// Reason says why nothing can be suggested.
	Reason   string `json:"reason,omitempty"`
	Pipeline string `json:"pipeline_name"`
	Path     string `json:"path,omitempty"`
	YAML     string `json:"yaml,omitempty"`
	Digest   string `json:"digest,omitempty"`
	Exists   bool   `json:"pipeline_exists"`
	Gated    bool   `json:"deploys_gated"`
	// GateAvailable is false when the forge's check results cannot be read.
	GateAvailable bool                      `json:"gate_available"`
	GateReason    string                    `json:"gate_reason,omitempty"`
	CheckName     string                    `json:"check_name"`
	PullRequest   *gitwriteback.PullRequest `json:"pull_request,omitempty"`
}

type testGateRequest struct {
	Mode   string `json:"mode"`
	Gate   bool   `json:"gate"`
	Digest string `json:"digest"`
}

func renderTestPipeline(p appwizard.TestPlan, branch, dir string) string {
	// ref: aaae1414a6b7
	var b strings.Builder
	b.WriteString("version: 1\nname: " + testGatePipeline + "\non:\n  push:\n    branches: [" + strconv.Quote(branch) + "]\n  pull_request: {}\n  manual: {}\n")
	b.WriteString("jobs:\n  test:\n    image: " + p.Image + "\n    steps:\n      - run: |\n")
	if dir != "" {
		b.WriteString("          cd " + dir + "\n")
	}
	for _, c := range p.Commands {
		b.WriteString("          " + c + "\n")
	}
	return b.String()
}

func testGateChecks(gs store.GitSource, check string) []string {
	// Waiting with no list already covers every check, naming one would narrow it.
	if gs.WaitForCI && len(gs.CIRequiredChecks) == 0 {
		return gs.CIRequiredChecks
	}
	if !gs.WaitForCI {
		return []string{check}
	}
	if slices.Contains(gs.CIRequiredChecks, check) {
		return gs.CIRequiredChecks
	}
	return append(slices.Clone(gs.CIRequiredChecks), check)
}

// testGatePlan reads the repository and builds the suggestion. On an error it
// has already written the response.
func (rt *Router) testGatePlan(w http.ResponseWriter, r *http.Request, app string, write bool) (testGateResource, store.GitSource, repoFixPlan, bool) {
	ctx := r.Context()
	out := testGateResource{Pipeline: testGatePipeline, CheckName: rt.pipelineContext(testGatePipeline)}
	fail := func(what string, err error) (testGateResource, store.GitSource, repoFixPlan, bool) {
		if errors.Is(err, errRepoFixSharedWrite) {
			writeError(w, http.StatusForbidden, repoFixSharedWriteMessage)
		} else {
			rt.writebackError(w, "api: test gate: "+what+" failed", err)
		}
		return out, store.GitSource{}, repoFixPlan{}, false
	}
	gs, target, reason, err := rt.repoFixTarget(r, app, write)
	if err != nil {
		return fail("find repository", err)
	}
	pipes, err := rt.pipelineStore.ListPipelines(ctx, app)
	if err != nil {
		rt.internalError(w, "api: test gate: list pipelines failed", err, slog.String("name", app))
		return out, gs, target, false
	}
	out.Exists = slices.ContainsFunc(pipes, func(p store.Pipeline) bool { return p.Name == testGatePipeline })
	out.Gated = gs.WaitForCI && (len(gs.CIRequiredChecks) == 0 || slices.Contains(gs.CIRequiredChecks, out.CheckName))
	if reason != "" {
		out.Reason = reason
		return out, gs, target, true
	}
	status, msg := rt.ciGateUnavailableFor(ctx, &gs)
	out.GateAvailable, out.GateReason = status == 0, msg

	dir := strings.Trim(path.Clean("/"+gs.BaseDirectory), "/")
	if !testGateDirRe.MatchString(dir) {
		out.Reason = "the base directory has characters that cannot go in a pipeline step"
		return out, gs, target, true
	}
	read := repoFixReader(ctx, target)
	var readErr error
	plan, ok := appwizard.DetectTestGate(func(name string) (string, bool) {
		text, found, err := read(path.Join(dir, name))
		if err != nil {
			readErr = err
		}
		return text, found && err == nil
	})
	if readErr != nil {
		return fail("read repository", readErr)
	}
	if !ok {
		out.Reason = "no test command found in the repository"
		return out, gs, target, true
	}
	yaml := renderTestPipeline(plan, gs.Branch, dir)
	sum := sha256.Sum256([]byte(yaml))
	out.Detected, out.Plan, out.YAML, out.Digest = true, &plan, yaml, hex.EncodeToString(sum[:])
	out.Path = path.Join(pipeline.DiscoverDirs("")[0], testGatePipeline+".yaml")
	return out, gs, target, true
}

// handleGetTestGate handles GET /api/v1/apps/{name}/test-gate.
func (rt *Router) handleGetTestGate(w http.ResponseWriter, r *http.Request) {
	if !rt.pipelinesReady(w) {
		return
	}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	out, _, _, ok := rt.testGatePlan(w, r, svc.Name, false)
	if ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// handleApplyTestGate applies a test gate to a git app.
// handleApplyTestGate handles POST /api/v1/apps/{name}/test-gate: store the
// reviewed pipeline or open a pull request with it, and optionally gate deploys.
func (rt *Router) handleApplyTestGate(w http.ResponseWriter, r *http.Request) {
	var req testGateRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Mode != testGateStore && req.Mode != testGatePR && req.Mode != testGateOnly {
		writeError(w, http.StatusBadRequest, "mode must be store, pull_request or gate")
		return
	}
	if req.Mode == testGatePR && req.Gate {
		// The check cannot report before the file is merged, so every deploy would be held.
		writeError(w, http.StatusBadRequest, "merge the pull request first, then turn the gate on with mode gate")
		return
	}
	if !rt.pipelinesReady(w) {
		return
	}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	out, gs, target, ok := rt.testGatePlan(w, r, svc.Name, req.Mode == testGatePR)
	if !ok {
		return
	}
	gate := req.Gate || req.Mode == testGateOnly
	if gate && !out.GateAvailable {
		writeError(w, http.StatusUnprocessableEntity, "deploys cannot wait for this test: "+out.GateReason)
		return
	}
	if req.Mode != testGateOnly {
		if !out.Detected {
			writeError(w, http.StatusConflict, "nothing to apply: "+out.Reason)
			return
		}
		if req.Digest != out.Digest {
			writeError(w, http.StatusConflict, "the pipeline is different from the one you reviewed, look at the preview again")
			return
		}
	}
	switch req.Mode {
	case testGateStore:
		if !rt.storeTestPipeline(w, r, svc.Name, out) {
			return
		}
		out.Exists = true
	case testGatePR:
		rt.openTestGatePR(w, r, target, out)
		return
	case testGateOnly:
		if !out.Exists {
			writeError(w, http.StatusConflict, "this app has no pipeline named "+testGatePipeline+" yet")
			return
		}
	}
	if gate {
		setter, ok := rt.gitSources.(ciGateSetter)
		if !ok {
			writeError(w, http.StatusNotImplemented, "CI gate is not available on this control plane")
			return
		}
		if err := setter.SetGitSourceCIGate(r.Context(), svc.Name, true, testGateChecks(gs, out.CheckName)); err != nil {
			rt.internalError(w, "api: test gate: set git source ci gate failed", err, slog.String("name", svc.Name))
			return
		}
		out.Gated = true
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) storeTestPipeline(w http.ResponseWriter, r *http.Request, app string, out testGateResource) bool {
	def, issues := pipeline.Validate([]byte(out.YAML))
	if len(issues) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "the suggested pipeline is invalid: "+issues[0].String())
		return false
	}
	now := time.Now().UTC()
	p := store.Pipeline{ID: newPipelineID(), AppName: app, Name: testGatePipeline, YAML: out.YAML, Enabled: true, CreatedAt: now, UpdatedAt: now}
	if !rt.stampPipelineGrant(w, r, def, &p) {
		return false
	}
	if _, err := rt.pipelineStore.CreatePipeline(r.Context(), p); errors.Is(err, store.ErrPipelineExists) {
		writeError(w, http.StatusConflict, "a pipeline named "+testGatePipeline+" already exists, edit it on the Pipelines tab")
		return false
	} else if err != nil {
		rt.internalError(w, "api: test gate: create pipeline failed", err, slog.String("name", app))
		return false
	}
	return true
}

func (rt *Router) openTestGatePR(w http.ResponseWriter, r *http.Request, target repoFixPlan, out testGateResource) {
	if _, found, err := repoFixReader(r.Context(), target)(out.Path); err != nil {
		rt.writebackError(w, "api: test gate: read repository failed", err)
		return
	} else if found {
		writeError(w, http.StatusConflict, out.Path+" already exists in the repository")
		return
	}
	_, lim := rt.writebackSettings(r.Context(), target.repo)
	branch := lim.BranchPrefix + "test-gate-" + out.Digest[:10]
	head, err := repoFixHead(r.Context(), target, branch)
	if err != nil {
		rt.writebackError(w, "api: test gate: look up branch failed", err)
		return
	}
	if head != "" {
		writeError(w, http.StatusConflict, "the branch "+branch+" already has this change: open or merge its pull request on the git host")
		return
	}
	resp, ok := rt.writeAndOpenPR(w, r, target.repo, gitCommitBody{
		Base: target.Base, Branch: branch, Message: "ci: run the tests in a pipeline",
		Changes: []gitwriteback.Change{{Path: out.Path, Content: out.YAML}}, OpenPR: true,
		PRTitle: "Run the tests in a pipeline",
		PRBody:  "This adds a pipeline file that runs the tests on every push and pull request. Check the commands and image before you merge.",
		baseSHA: target.baseSHA,
	}, target.cred)
	if !ok {
		return
	}
	out.PullRequest = resp.PullRequest
	writeJSON(w, http.StatusCreated, out)
}

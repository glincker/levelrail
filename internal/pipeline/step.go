package pipeline

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/spec"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

var (
	secretRefRe = regexp.MustCompile(`secrets\.([A-Za-z_][A-Za-z0-9_]*)`)
	varRefRe    = regexp.MustCompile(`^vars\.([A-Za-z_][A-Za-z0-9_]*)$`)
	outputRe    = regexp.MustCompile(`^::set-output name=([A-Za-z0-9_.-]+)::(.*)$`)
)

// execStep runs one step and returns its exit code (when it ran a command)
// and an error when it failed.
func (jr *jobRun) execStep(ctx context.Context, k int, p plannedStep, step Step) (*int, error) {
	switch p.Kind {
	case KindSetup:
		return nil, jr.setup(ctx, k)
	case KindRun, KindTest, KindArtifactUpload, KindArtifactDownload:
		return jr.execContainerStep(ctx, k, p, step)
	case KindArtifactRestore:
		return nil, jr.restoreArtifacts(ctx, k)
	case KindArtifactCollect:
		return nil, jr.collectArtifacts(ctx, k)
	}
	return nil, jr.execControlStep(ctx, k, p, step)
}

var errScopedSecrets = errors.New("instance pipelines cannot use secrets or vars")

// stepScope resolves the scope for a step, fetching every secret it
// references and registering the values for log masking.
func (jr *jobRun) stepScope(ctx context.Context, step Step, texts ...string) (Scope, error) {
	sc := jobScope(jr.run, jr.def, jr.row, jr.all)
	jr.addOutputScope(&sc)
	sc.Success = true
	names := map[string]bool{}
	for _, n := range step.Secrets {
		names[n] = true
	}
	all := append([]string{}, texts...)
	all = append(all, mapText(step.Env)...)
	all = append(all, mapText(step.With)...)
	if jr.jd.Environment == "" {
		all = append(all, mapText(jr.jd.Env)...)
		all = append(all, mapText(jr.def.Env)...)
	}
	for _, t := range all {
		for _, m := range secretRefRe.FindAllStringSubmatch(t, -1) {
			names[m[1]] = true
		}
	}
	scope, projectID := store.ParsePipelineOwner(jr.run.AppName)
	vars := varRefs(all...)
	if jr.run.Isolation != "" && (len(names) > 0 || (scope == store.PipelineScopeProject && len(vars) > 0)) {
		return sc, errIsolatedSecrets
	}
	// Save and Start already refuse this; nothing may resolve under the instance owner key.
	if scope == store.PipelineScopeInstance && (len(names) > 0 || len(vars) > 0) {
		return sc, errScopedSecrets
	}
	if scope == store.PipelineScopeProject {
		if err := jr.addProjectVars(ctx, &sc, projectID, vars); err != nil {
			return sc, err
		}
		if len(names) > 0 {
			if err := jr.checkSecretGrant(ctx); err != nil {
				return sc, err
			}
		}
	}
	for n := range names {
		v, err := jr.resolveSecret(ctx, scope, projectID, n)
		if err != nil {
			return sc, fmt.Errorf("secret %q: %w", n, err)
		}
		sc.Vars["secrets."+n] = v
		jr.mask.add(v)
	}
	return sc, nil
}

var errNotInProjectEnv = errors.New("not set in this project's env")

func (jr *jobRun) addProjectVars(ctx context.Context, sc *Scope, projectID string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	if jr.e.cfg.ProjectEnv == nil {
		return errors.New("project env is not configured on this control plane")
	}
	vars, err := jr.e.cfg.ProjectEnv.ListProjectEnvVars(ctx, projectID)
	if err != nil {
		return fmt.Errorf("read project vars: %w", err)
	}
	for _, n := range names {
		v, ok := vars[n]
		if !ok {
			return fmt.Errorf("variable %q: %w", n, errNotInProjectEnv)
		}
		sc.Vars["vars."+n] = v
	}
	return nil
}

// checkSecretGrant re-checks on every read that whoever saved the secret
// references may still read them, whatever triggered the run.
func (jr *jobRun) checkSecretGrant(ctx context.Context) error {
	if jr.e.cfg.Ops == nil {
		return errors.New("project secrets cannot be authorized on this control plane")
	}
	p, err := jr.e.cfg.Store.GetPipeline(ctx, jr.run.PipelineID)
	if err != nil {
		return fmt.Errorf("load pipeline: %w", err)
	}
	if p.AppName != jr.run.AppName {
		return errors.New("the run does not belong to this pipeline's owner")
	}
	return jr.e.cfg.Ops.AuthorizeSecretRefs(ctx, p)
}

// resolveSecret reads from the run owner's own namespace only.
func (jr *jobRun) resolveSecret(ctx context.Context, scope, projectID, name string) (string, error) {
	if jr.e.cfg.Secrets == nil {
		return "", errors.New("secrets are not configured on this control plane")
	}
	if scope != store.PipelineScopeProject {
		if err := spec.AppNamespace(jr.run.AppName); err != nil {
			return "", err
		}
		return jr.e.cfg.Secrets.Resolve(ctx, jr.run.AppName, name)
	}
	if jr.e.cfg.ProjectEnv == nil {
		return "", errors.New("project env is not configured on this control plane")
	}
	// A deleted secret can leave ciphertext behind, so the key list is authoritative.
	keys, err := jr.e.cfg.ProjectEnv.ListProjectSecretEnvKeys(ctx, projectID)
	if err != nil {
		return "", fmt.Errorf("read project secrets: %w", err)
	}
	if !slices.Contains(keys, name) {
		return "", errNotInProjectEnv
	}
	return jr.e.cfg.Secrets.Resolve(ctx, store.ProjectEnvSecretsKey(projectID), name)
}

func mapText(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func (jr *jobRun) stepEnv(ctx context.Context, step Step, sc Scope) (map[string]string, error) {
	env := map[string]string{
		"CI": "true", "PIPELINE_RUN_ID": jr.run.ID, "PIPELINE_RUN_NUMBER": fmt.Sprint(jr.run.Number), "PIPELINE_JOB": jr.row.Key,
		"PIPELINE_SHA": jr.run.CommitSHA, "PIPELINE_REF": jr.run.Ref, "PIPELINE_APP": store.PipelineOwnerApp(jr.run.AppName),
		"PIPELINE_TRIGGER": jr.run.TriggerKind,
	}
	jr.triggerEnv(env)
	shardEnv(env, jr.jd, jr.row.MatrixJSON)
	if jr.jobStatus != "" {
		env["PIPELINE_JOB_STATUS"] = jr.jobStatus
	}
	maps.Copy(env, jr.runEnv)
	for _, layer := range []map[string]string{jr.def.Env, jr.jd.Env, step.Env} {
		for k, v := range layer {
			iv, err := Interpolate(v, sc)
			if err != nil {
				return nil, fmt.Errorf("env %s: %w", k, err)
			}
			env[k] = iv
		}
	}
	for _, n := range step.Secrets {
		env[n] = sc.Vars["secrets."+n]
	}
	if jr.jd.OIDC != nil && jr.run.Isolation == "" && !store.IsReservedPipelineOwner(jr.run.AppName) {
		if jr.jd.OIDC.Audience != "" {
			token, err := jr.oidcToken(ctx, jr.jd.OIDC.Audience)
			if err != nil {
				return nil, err
			}
			env["PIPELINE_OIDC_TOKEN"] = token
			jr.mask.addMinted(jr.run.AppName, token)
		}
		reqURL, reqToken, err := jr.oidcRequestCreds()
		if err != nil {
			return nil, err
		}
		if reqURL != "" {
			env["PIPELINE_OIDC_REQUEST_URL"] = reqURL
			env["PIPELINE_OIDC_REQUEST_TOKEN"] = reqToken
			jr.mask.addMinted(jr.run.AppName, reqToken)
		}
	}
	return env, nil
}

// oidcTokenReq builds the request template every oidc token this job
// mints shares, minus the audience itself.
func (jr *jobRun) oidcTokenReq() OIDCTokenRequest {
	return OIDCTokenRequest{
		Subject:    fmt.Sprintf("repo:%s:ref:%s:job:%s", jr.run.AppName, jr.run.Ref, jr.row.Key),
		Repo:       jr.run.AppName,
		Ref:        jr.run.Ref,
		PipelineID: jr.run.PipelineID,
	}
}

// oidcToken mints this job's opted-in OIDC token for audience via the
// engine's configured OIDCIssuer, or fails clearly when none is
// configured: a job silently getting no token would surface as a
// confusing cloud provider auth failure with no clue why.
func (jr *jobRun) oidcToken(ctx context.Context, audience string) (string, error) {
	if jr.e.cfg.OIDCIssuer == nil {
		return "", errors.New("job requests an oidc token but no OIDC issuer is configured on this control plane")
	}
	req := jr.oidcTokenReq()
	req.Audience = audience
	token, err := jr.e.cfg.OIDCIssuer(ctx, req)
	if err != nil {
		return "", fmt.Errorf("mint oidc token: %w", err)
	}
	return token, nil
}

// oidcRequestCreds returns the runtime token request URL and bearer
// token for this job run, registering them with the engine on first
// call and reusing the same token for every step after. audiences
// beyond Audience (Job.OIDC.Audiences) require cfg.OIDCRequestURL to be
// configured; asking for them with no such endpoint wired fails clearly
// instead of handing the job an unreachable URL it can't debug from
// inside a container.
func (jr *jobRun) oidcRequestCreds() (url, token string, err error) {
	audiences := oidcAllowedAudiences(jr.jd)
	if len(audiences) == 0 {
		return "", "", nil
	}
	if len(jr.jd.OIDC.Audiences) > 0 && jr.e.cfg.OIDCRequestURL == "" {
		return "", "", errors.New("job lists oidc.audiences but no runtime token request endpoint is configured on this control plane")
	}
	if jr.e.cfg.OIDCRequestURL == "" {
		return "", "", nil
	}
	jr.mu.Lock()
	existing := jr.oidcReqToken
	jr.mu.Unlock()
	if existing != "" {
		return jr.e.cfg.OIDCRequestURL, existing, nil
	}
	if jr.e.cfg.OIDCIssuer == nil {
		return "", "", errors.New("job requests an oidc token but no OIDC issuer is configured on this control plane")
	}
	reqToken, terr := newOIDCRequestToken()
	if terr != nil {
		return "", "", terr
	}
	jr.e.oidcRequests.register(reqToken, audiences, jr.oidcTokenReq())
	jr.mu.Lock()
	jr.oidcReqToken = reqToken
	jr.mu.Unlock()
	return jr.e.cfg.OIDCRequestURL, reqToken, nil
}

func (jr *jobRun) execContainerStep(ctx context.Context, k int, p plannedStep, step Step) (*int, error) {
	script, err := jr.stepScript(p.Kind, step)
	if err != nil {
		return nil, err
	}
	sc, err := jr.stepScope(ctx, step, script)
	if err != nil {
		return nil, err
	}
	body, exprEnv, err := InterpolateScript(script, sc)
	if err != nil {
		return nil, err
	}
	env, err := jr.stepEnv(ctx, step, sc)
	if err != nil {
		return nil, err
	}
	maps.Copy(env, exprEnv)
	cid, err := jr.ensureContainer(ctx)
	if err != nil {
		return nil, err
	}
	if jr.wantsSplit(p.Kind, script) {
		if err := jr.prepareSplit(ctx, k, cid, env); err != nil {
			return nil, err
		}
	}
	return jr.exec(ctx, k, cid, buildScript(env, body))
}

func (jr *jobRun) stepScript(kind string, step Step) (string, error) {
	switch kind {
	case KindTest:
		return step.With["command"], nil
	case KindArtifactUpload:
		name := step.With["name"]
		if !safeArtifactName(name) {
			return "", fmt.Errorf("invalid artifact name %q", name)
		}
		path, err := cleanVolumePath(step.With["path"])
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("mkdir -p /artifacts/%s && cp -a %s /artifacts/%s/", name, shellQuote(path), name), nil
	case KindArtifactDownload:
		name := step.With["name"]
		if !safeArtifactName(name) {
			return "", fmt.Errorf("invalid artifact name %q", name)
		}
		// No path means the workspace root, which the literal check would refuse.
		dest := "."
		if p := step.With["path"]; p != "" {
			var err error
			if dest, err = cleanVolumePath(p); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("test -d /artifacts/%s || { echo 'artifact %s not found' >&2; exit 1; }\nmkdir -p %s && cp -a /artifacts/%s/. %s/", name, name, shellQuote(dest), name, shellQuote(dest)), nil
	}
	return step.Run, nil
}

// cleanVolumePath keeps an upload or download path inside the workspace.
// Expressions are left to the later interpolation, so they pass through.
func cleanVolumePath(p string) (string, error) {
	if strings.Contains(p, "${{") {
		return p, nil
	}
	return cleanArtifactPath(p)
}

var artifactNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func safeArtifactName(n string) bool { return artifactNameRe.MatchString(n) }

func buildScript(env map[string]string, body string) string {
	var sb strings.Builder
	sb.WriteString("exec 2>&1\nset -e\ncd /workspace\n")
	for _, k := range sortedKeys(env) {
		if envKeyRe.MatchString(k) {
			fmt.Fprintf(&sb, "export %s=%s\n", k, shellQuote(env[k]))
		}
	}
	sb.WriteString(body)
	sb.WriteString("\n")
	return sb.String()
}

// exec streams a script through `sh -s` in the container so secrets never
// appear in the exec's argv.
func (jr *jobRun) exec(ctx context.Context, k int, cid, script string) (*int, error) {
	rc, err := jr.rt.ExecWithInput(ctx, cid, []string{"sh", "-s"}, strings.NewReader(script))
	if err != nil {
		return nil, fmt.Errorf("exec: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = rc.Close() })
	defer func() {
		stop()
		_ = rc.Close()
	}()
	readErr := readLines(rc, func(line string) {
		if m := outputRe.FindStringSubmatch(line); m != nil {
			jr.setOutput(m[1], m[2])
		}
		jr.sink.Line(k, "stdout", line)
	})
	if readErr == nil {
		zero := 0
		return &zero, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var ee *docker.ExecExitError
	if errors.As(readErr, &ee) {
		code := ee.ExitCode
		return &code, fmt.Errorf("exited with code %d", code)
	}
	return nil, fmt.Errorf("read output: %w", readErr)
}

func (jr *jobRun) setOutput(name, value string) {
	jr.mu.Lock()
	jr.outputs[name] = jr.mask.mask(value)
	jr.mu.Unlock()
}

// setup checks out the repository into the job workspace and starts the job
// container. Re-running it on resume only recreates the container.
func (jr *jobRun) setup(ctx context.Context, k int) error {
	if _, err := jr.ensureContainer(ctx); err != nil {
		return err
	}
	if jr.jd.Checkout != nil && !*jr.jd.Checkout {
		jr.sink.Line(k, "stdout", "checkout disabled")
		return nil
	}
	if jr.e.cfg.Source == nil {
		jr.sink.Line(k, "stdout", "no repository source configured, skipping checkout")
		return nil
	}
	repo, ok, err := jr.repoInfo(ctx)
	if errors.Is(err, ErrNoRepo) {
		jr.sink.Line(k, "stdout", "app has no connected repository, skipping checkout")
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve repository: %w", err)
	}
	if !ok {
		return nil
	}
	return jr.checkout(ctx, k, repo.url, repo.token)
}

// AllowHTTPAuthEnv lets a git credential travel over plain http, for a LAN git server.
const AllowHTTPAuthEnv = "APP_GIT_ALLOW_HTTP_CREDENTIALS"

// CleartextCredential reports whether a credential sent to repoURL would be readable on the network.
func CleartextCredential(repoURL string) bool {
	return strings.HasPrefix(httpOrigin(repoURL), "http://") && !netguard.Allowed(AllowHTTPAuthEnv)
}

// httpOrigin is "scheme://host/" for an http(s) URL, else "".
func httpOrigin(repoURL string) string {
	u, err := url.Parse(repoURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/"
}

type repoRef struct{ url, token string }

// repoInfo returns ok=false for project and instance pipelines, which have no repository.
func (jr *jobRun) repoInfo(ctx context.Context) (repoRef, bool, error) {
	if store.IsReservedPipelineOwner(jr.run.AppName) {
		return repoRef{}, false, nil
	}
	url, token, err := jr.e.cfg.Source.RepoInfo(ctx, jr.run.AppName)
	if err != nil {
		return repoRef{}, false, err
	}
	return repoRef{url, token}, true, nil
}

func (jr *jobRun) checkout(ctx context.Context, k int, url, token string) error {
	e := jr.e
	// A fork's branch name means something else in the base repository.
	if forkRun(jr.run) && jr.run.CommitSHA == "" {
		return errors.New("checkout: a pull request run from a fork needs a commit sha")
	}
	ref := firstNonEmpty(jr.run.CommitSHA, jr.run.Ref, "HEAD")
	if strings.HasPrefix(ref, "-") || strings.HasPrefix(jr.run.Ref, "-") || strings.HasPrefix(jr.run.CommitSHA, "-") {
		return fmt.Errorf("checkout: refusing ref or commit starting with a dash")
	}
	auth := map[string]string{}
	if token != "" && CleartextCredential(url) {
		return fmt.Errorf("checkout: refusing to send a token over plain http (set %s=true to allow)", AllowHTTPAuthEnv)
	}
	if origin := httpOrigin(url); token != "" && origin != "" {
		basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		jr.mask.addMinted(jr.run.AppName, token)
		jr.mask.addMinted(jr.run.AppName, basic)
		// Environment, not -c: argv is visible to process listings. Scoped so no other host gets it.
		auth = map[string]string{
			"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "http." + origin + ".extraHeader",
			"GIT_CONFIG_VALUE_0": "Authorization: Basic " + basic,
		}
	}
	name := e.jobPrefix(jr.run.ID, jr.row.ID) + "-git"
	id, err := jr.rt.Create(ctx, docker.ContainerSpec{
		Name: name, Image: e.cfg.GitImage, Entrypoint: keepAliveEntrypoint,
		Volumes: []docker.VolumeMount{{Name: e.workspaceVolume(jr.run.ID, jr.row.ID), ContainerPath: "/workspace"}},
	})
	if err != nil {
		return fmt.Errorf("create checkout container: %w", err)
	}
	defer func() { _ = jr.rt.Remove(context.WithoutCancel(ctx), id, true) }()
	if err := jr.rt.Start(ctx, id); err != nil {
		return fmt.Errorf("start checkout container: %w", err)
	}
	target := "FETCH_HEAD"
	if jr.run.CommitSHA != "" {
		target = jr.run.CommitSHA
	}
	body := fmt.Sprintf("git init -q .\ngit remote add origin %s\ngit fetch -q --depth 1 -- origin %s || git fetch -q -- origin\ngit checkout -q --force %s --\n",
		shellQuote(url), shellQuote(ref), shellQuote(target))
	if jr.run.Isolation != "" {
		// A retry reuses the workspace; drop git config the earlier attempt could have written.
		body = "rm -rf ./.git\n" + body
	}
	jr.sink.Line(k, "stdout", fmt.Sprintf("checking out %s", ref))
	if _, err := jr.exec(ctx, k, id, buildScript(auth, body)); err != nil {
		return fmt.Errorf("checkout: %w", err)
	}
	return nil
}

func (jr *jobRun) execControlStep(ctx context.Context, k int, p plannedStep, step Step) error {
	if jr.run.Isolation != "" && p.Kind != KindNotify {
		return errIsolatedStep
	}
	if p.Kind == KindBackup || p.Kind == KindRunJob {
		return jr.execOpsStep(ctx, k, p, step)
	}
	if p.Kind == KindRelease {
		return jr.execReleaseStep(ctx, k, step)
	}
	act := jr.e.cfg.Actions
	if act == nil {
		return errors.New("build and deploy actions are not configured on this control plane")
	}
	sc, err := jr.stepScope(ctx, step)
	if err != nil {
		return err
	}
	with := mapValues(step.With, func(v string) string {
		out, ierr := Interpolate(v, sc)
		if ierr != nil && err == nil {
			err = ierr
		}
		return out
	})
	if err != nil {
		return err
	}
	logf := func(line string) { jr.sink.Line(k, "stdout", line) }
	app := jr.run.AppName

	switch p.Kind {
	case KindBuild:
		tag := firstNonEmpty(with["tag"], shortSHA(jr.run.CommitSHA), "run"+fmt.Sprint(jr.run.Number))
		addFiles, err := jr.buildFileAdder(k, step)
		if err != nil {
			return err
		}
		image, err := act.Build(ctx, BuildRequest{
			App: app, Ref: jr.run.Ref, SHA: jr.run.CommitSHA, Type: with["type"], Context: with["context"], Dockerfile: with["dockerfile"],
			Image: firstNonEmpty(with["image"], jr.e.cfg.NamePrefix+"/"+app), Tag: tag, PullRequest: PullRequestRun(jr.run),
			AddFiles: addFiles,
		}, logf)
		if err != nil {
			return fmt.Errorf("build: %w", err)
		}
		jr.setOutput("image", image)
		if step.ID != "" {
			jr.setOutput("steps."+step.ID+".image", image)
		}
		logf("built " + image)
	case KindDeploy:
		image := firstNonEmpty(with["image"], jr.upstreamImage())
		if image == "" {
			return errors.New("deploy needs with.image or a needed job that outputs an image")
		}
		wait := 5 * time.Minute
		if v := with["wait"]; v != "" {
			d, perr := time.ParseDuration(v)
			if perr != nil {
				return fmt.Errorf("with.wait: %w", perr)
			}
			wait = d
		}
		svc := firstNonEmpty(with["service"], app)
		if err := act.Deploy(ctx, DeployRequest{Service: svc, Image: image, Strategy: with["strategy"], Wait: wait}, logf); err != nil {
			return fmt.Errorf("deploy %s: %w", svc, err)
		}
		jr.setOutput("deployed_image", image)
	case KindPromote:
		image, err := act.Promote(ctx, with["from"], with["to"], logf)
		if err != nil {
			return fmt.Errorf("promote %s to %s: %w", with["from"], with["to"], err)
		}
		jr.setOutput("image", image)
	case KindRollback:
		svc := firstNonEmpty(with["service"], app)
		image, err := act.Rollback(ctx, svc, logf)
		if err != nil {
			return fmt.Errorf("rollback %s: %w", svc, err)
		}
		jr.setOutput("image", image)
	case KindNotify:
		jr.mu.Lock()
		ok := !jr.failed
		jr.mu.Unlock()
		switch with["on"] {
		case "failure":
			if ok {
				return nil
			}
		case "success":
			if !ok {
				return nil
			}
		}
		if ch := with["channel"]; ch != "" {
			// An untrusted run must not choose where a message goes.
			if jr.run.Isolation != "" {
				return errIsolatedStep
			}
			if err := act.NotifyChannel(ctx, jr.run.AppName, ch, ok, jr.mask.mask(with["message"])); err != nil {
				return fmt.Errorf("notify: %w", err)
			}
			logf("notification sent")
			return nil
		}
		target := firstNonEmpty(with["app"], app)
		if jr.run.Isolation != "" {
			target = app
		}
		if err := act.Notify(ctx, target, ok, with["message"]); err != nil {
			return fmt.Errorf("notify: %w", err)
		}
		logf("notification sent")
	default:
		return fmt.Errorf("unsupported step kind %q", p.Kind)
	}
	return nil
}

// upstreamImage finds the image output of the nearest needed job.
func (jr *jobRun) upstreamImage() string {
	jr.mu.Lock()
	if v := jr.outputs["image"]; v != "" {
		jr.mu.Unlock()
		return v
	}
	jr.mu.Unlock()
	sc := jobScope(jr.run, jr.def, jr.row, jr.all)
	var needs []string
	for k := range sc.Vars {
		if n, ok := strings.CutSuffix(k, ".outputs.image"); ok && strings.HasPrefix(n, "needs.") {
			needs = append(needs, k)
		}
	}
	if len(needs) == 0 {
		return ""
	}
	return sc.Vars[sortedFirst(needs)]
}

func sortedFirst(s []string) string {
	best := s[0]
	for _, v := range s[1:] {
		if v < best {
			best = v
		}
	}
	return best
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// triggerEnv exposes run parameters and a webhook payload as plain
// environment variables. They are data: nothing evaluates them.
func (jr *jobRun) triggerEnv(env map[string]string) {
	var inputs map[string]string
	if json.Unmarshal([]byte(jr.run.InputsJSON), &inputs) == nil {
		for k, v := range inputs {
			env["PIPELINE_INPUT_"+strings.ToUpper(k)] = v
		}
	}
	if jr.run.TriggerKind == TriggerWebhook {
		env["PIPELINE_WEBHOOK_PAYLOAD"] = jr.run.TriggerPayload
		env["PIPELINE_WEBHOOK_CONTENT_TYPE"] = jr.run.TriggerContentType
	}
	certEnv(env, jr.run)
}

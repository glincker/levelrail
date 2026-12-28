package iac

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

// AppTarget is an App and where its document puts it. A project or environment
// that is named but has no id yet is created by the same apply.
type AppTarget struct {
	App           string
	Project       string
	ProjectID     string
	Environment   string
	EnvironmentID string
}

// SourceAccessFunc reports why the applying caller may not connect a repository
// to an app, new or live; connection is set when a saved git connection is used.
type SourceAccessFunc func(target AppTarget, connection bool) error

// CIGateFunc reports why the CI status of a repository cannot be read, so
// waitForCI could not be saved for it. connectionID may be empty.
type CIGateFunc func(repository, connectionID string) error

// DeployWeakenReason starts the part of an App change's reason that names what
// loosens when, from where and how safely the app deploys.
const DeployWeakenReason = "weakens a deploy protection"

// sourceSettings maps a declared field to its deploy-settings key.
var sourceSettings = []struct{ block, field, wire string }{
	{"source", "trigger", "trigger_mode"},
	{"source", "branches", "branch_pattern"},
	{"source", "tags", "tag_pattern"},
	{"source", "waitForCI", "wait_for_ci"},
	{"source", "requiredChecks", "ci_required_checks"},
	{"source", "dependencyFilter", "dependency_filter"},
	{"source", "submodules", "fetch_submodules"},
	{"source", "lfs", "fetch_lfs"},
	{"source", "reportStatus", "report_status"},
	{"build", "watchPaths", "deploy_paths"},
	{"build", "watchPathsIgnore", "deploy_paths_ignore"},
}

// buildInputs are the build members a document always owns; a change to one
// starts a new build.
var buildInputs = []string{"type", "path", "baseDirectory", "command", "publish"}

// sourceWrite is what one apply has to write for an app's repository.
type sourceWrite struct {
	// connect is the PUT git-source body, nil when nothing there changed.
	connect  map[string]any
	settings map[string]any
	// inputs is the build-args body, set only alongside connect.
	inputs   map[string]any
	previews *bool
	// trigger is saved after everything else, so no push deploys ahead of the gates.
	trigger string
	// parked is set when connect holds the source on manual until trigger is saved.
	parked bool
	// weak names what each write loosens; it reaches the audit once that write succeeded.
	weak struct{ connect, settings, previews, trigger []string }
	// rebuild starts a build of the branch once everything else is saved.
	rebuild bool
	// connected is set by the apply once connect is saved.
	connected bool
	// noRestart is set while there is no built image a restart could run.
	noRestart bool
	mark      string
	live      map[string]any
}

func (w *sourceWrite) changes() bool {
	// ref: 8dddb2ecb415
	return w.connect != nil || len(w.settings) > 0 || w.previews != nil || w.trigger != ""
}

func (w *sourceWrite) weakens() []string {
	return slices.Concat(w.weak.connect, w.weak.settings, w.weak.previews, w.weak.trigger)
}

func blockOf(f map[string]any, k string) map[string]any {
	m, _ := f[k].(map[string]any)
	return m
}

// planSource compares the declared repository with the live one. It returns nil
// for an app that declares none, and ok false after failing the item.
func (p *planner) planSource(r *Resource, f map[string]any, live *liveApp) (w *sourceWrite, ok bool) {
	wantSrc, wantBuild := blockOf(f, "source"), blockOf(f, "build")
	if wantSrc == nil {
		return nil, true
	}
	var want struct {
		Source sourceFields `json:"source"`
		Build  buildFields  `json:"build"`
	}
	if err := remarshal(f, &want); err != nil {
		p.fail(r, "encode the source of app %s: %v", r.Name, err)
		return nil, false
	}
	// The build decides the image, so a document with a source never compares it.
	delete(f, "image")
	delete(f, "registryCredential")
	if err, denied := p.st.denied[gitSourceKey(r.Name)]; denied {
		code := CodeReadFailed
		if IsUnavailable(err) {
			code = CodeUnavailable
		}
		p.failCode(r, code, "the repository of app %s cannot be read: %v", r.Name, err)
		return nil, false
	}
	w = &sourceWrite{live: map[string]any{}}
	var cur *wireGitSource
	if live != nil {
		cur = live.source
	}
	if cur != nil {
		if what := cur.fanOut(); what != "" {
			p.failCode(r, CodeGitSourceRefused, "app %s is connected to a repository that builds %s, which an App document cannot describe; leave out spec.source to keep it", r.Name, what)
			return nil, false
		}
		liveSrc, liveBuild := sourceFromWire(cur)
		if sameRepository(liveSrc.Repository, want.Source.Repository) {
			liveSrc.Repository = want.Source.Repository
		}
		w.live["source"] = declaredOnly(toMap(liveSrc), wantSrc, nil)
		w.live["build"] = declaredOnly(toMap(liveBuild), wantBuild, buildInputs)
	}
	have := w.live
	repoChanged := cur != nil && blockOf(have, "source")["repository"] != any(want.Source.Repository)
	connID, ok := p.resolveConnection(r, want.Source, cur, repoChanged)
	if !ok {
		return nil, false
	}
	branchChanged := want.Source.Branch != "" && blockOf(have, "source")["branch"] != any(want.Source.Branch)
	buildChanged := false
	for _, k := range buildInputs {
		buildChanged = buildChanged || !reflect.DeepEqual(blockOf(have, "build")[k], wantBuild[k])
	}
	inputsChanged := false
	for _, k := range []string{"args", "secrets"} {
		v, declared := wantBuild[k]
		inputsChanged = inputsChanged || (declared && !reflect.DeepEqual(blockOf(have, "build")[k], v))
	}
	if inputsChanged {
		w.inputs = buildInputsBody(want.Build, cur)
	}
	w.rebuild = cur == nil || repoChanged || branchChanged || buildChanged || inputsChanged
	if w.rebuild || connID != "" {
		w.connect = map[string]any{"build_type": want.Build.Type, "build_path": want.Build.repoPath(), "base_directory": want.Build.BaseDirectory,
			"build_command": want.Build.Command, "publish_dir": want.Build.Publish}
		// An unchanged repository is left out, so a login saved in the live address survives.
		if cur == nil || repoChanged {
			w.connect["repo_url"] = want.Source.Repository
		}
		if want.Source.Branch != "" {
			w.connect["branch"] = want.Source.Branch
		}
		if connID != "" {
			w.connect["connection_id"] = connID
		}
	}
	w.settings = map[string]any{}
	for _, s := range sourceSettings {
		v, declared := blockOf(f, s.block)[s.field]
		if !declared || reflect.DeepEqual(blockOf(have, s.block)[s.field], v) {
			continue
		}
		if s.field == "branches" || s.field == "tags" {
			v = strings.Join(stringList(v), "\n")
		}
		w.settings[s.wire] = v
	}
	if v := want.Source.Previews; v != nil && blockOf(have, "source")["previews"] != any(*v) {
		w.previews = v
	}
	if !p.sourceAllowed(r, w, connID != "") || !p.ciGateReady(r, w, want.Source, cur, connID, repoChanged) {
		return nil, false
	}
	if cur != nil {
		w.noteWeakens(cur, want.Source, branchChanged)
	}
	w.holdTrigger(cur, repoChanged, branchChanged || connID != "")
	p.markSource(r, w, want.Source.Repository, live, repoChanged)
	return w, true
}

// buildInputsBody replaces both sets, so an undeclared one keeps its live value.
func buildInputsBody(want buildFields, cur *wireGitSource) map[string]any {
	args, secrets := want.Args, want.Secrets
	if cur != nil && args == nil {
		args = cur.BuildArgs
	}
	if cur != nil && secrets == nil {
		secrets = cur.BuildSecretNames
	}
	return map[string]any{"args": args, "secret_names": secrets}
}

// declaredOnly drops live members the document leaves out, except those in owned.
func declaredOnly(live, want map[string]any, owned []string) map[string]any {
	keep := map[string]bool{}
	for _, k := range owned {
		keep[k] = true
	}
	for k := range live {
		if _, declared := want[k]; !declared && !keep[k] {
			delete(live, k)
		}
	}
	return live
}

func (p *planner) sourceAllowed(r *Resource, w *sourceWrite, connection bool) bool {
	if p.opts.SourceAccess == nil || !w.changes() {
		return true
	}
	return p.permitted(r, p.opts.SourceAccess(p.appTarget(r), connection))
}

// permitted fails the item when an access check answered an error.
func (p *planner) permitted(r *Resource, err error) bool {
	if err == nil {
		return true
	}
	it := p.add(r, ActionError, nil, nil, nil)
	it.Code, it.Denied = CodePermissionDenied, true
	it.Reason = "not permitted: " + err.Error()
	return false
}

func (p *planner) appTarget(r *Resource) AppTarget {
	project, env := stringField(r.Fields, "project"), stringField(r.Fields, "environment")
	t := AppTarget{App: r.Name, Project: project, Environment: env}
	if project != "" {
		t.ProjectID = p.st.projects[project].ID
	}
	if env != "" {
		t.EnvironmentID = p.st.envs[envKey(project, env)].ID
	}
	return t
}

// ciGateReady refuses a CI gate the server could not save or read, before
// anything is written.
func (p *planner) ciGateReady(r *Resource, w *sourceWrite, want sourceFields, cur *wireGitSource, connID string, repoChanged bool) bool {
	wait := cur != nil && cur.WaitForCI
	if want.WaitForCI != nil {
		wait = *want.WaitForCI
	}
	_, gate := w.settings["wait_for_ci"]
	_, checks := w.settings["ci_required_checks"]
	if !wait || !gate && !checks && !repoChanged && connID == "" {
		return true
	}
	if connID == "" && cur != nil && !repoChanged {
		connID = cur.ConnectionID
	}
	why := ""
	if !strings.HasPrefix(want.Repository, "https://") {
		why = "CI status is only read for an https repository"
	} else if p.opts.CIGate != nil {
		if err := p.opts.CIGate(want.Repository, connID); err != nil {
			why = err.Error()
		}
	}
	if why == "" {
		return true
	}
	p.failCode(r, CodeGitSourceRefused, "app %s cannot wait for CI: %s; set source.waitForCI to false to deploy without it", r.Name, why)
	return false
}

// noteWeakens names what the write loosens on a source that is already connected.
func (w *sourceWrite) noteWeakens(cur *wireGitSource, want sourceFields, branchChanged bool) {
	if from := cur.connectionLabel(); want.Connection != "" && from != want.Connection {
		w.weak.connect = append(w.weak.connect, fmt.Sprintf("changes the git connection from %s to %s", cmp.Or(from, "none"), want.Connection))
	}
	if branchChanged {
		w.weak.connect = append(w.weak.connect, fmt.Sprintf("changes the deployed branch from %s to %s", cur.Branch, want.Branch))
	}
	set := func(wire string) bool { _, ok := w.settings[wire]; return ok }
	add := func(what string) { w.weak.settings = append(w.weak.settings, what) }
	if set("wait_for_ci") && cur.WaitForCI {
		add("deploys no longer wait for CI")
	} else if set("ci_required_checks") && cur.WaitForCI && fewerChecks(cur.CIRequiredChecks, *want.RequiredChecks) {
		add("fewer CI checks are required")
	}
	if set("branch_pattern") {
		// No pattern means only the source's own branch.
		own := func(list []string, branch string) []string {
			if len(list) == 0 {
				return []string{branch}
			}
			return list
		}
		if widerPatterns(own(spec.ParseRefPatterns(cur.BranchPattern), cur.Branch), own(*want.Branches, cmp.Or(want.Branch, cur.Branch))) {
			add("more branches can deploy")
		}
	}
	if set("tag_pattern") && widerPatterns(spec.ParseRefPatterns(cur.TagPattern), *want.Tags) {
		add("more tags can deploy")
	}
	if w.previews != nil && *w.previews {
		w.weak.previews = []string{"turns on preview deploys"}
	}
	if from := cmp.Or(cur.TriggerMode, spec.TriggerModePush); set("trigger_mode") && want.Trigger != spec.TriggerModeManual && want.Trigger != from {
		w.weak.trigger = []string{fmt.Sprintf("changes the deploy trigger from %s to %s", from, want.Trigger)}
	}
}

// fewerChecks reports whether a listed check is dropped. An empty list requires
// every check that is reported, so naming some of them drops the others.
func fewerChecks(old, next []string) bool {
	if len(old) == 0 {
		return len(next) > 0
	}
	return slices.ContainsFunc(old, func(c string) bool { return !slices.Contains(next, c) })
}

// widerPatterns reports whether next may match a ref that old did not. A list
// without a positive pattern matches everything its negations leave.
func widerPatterns(old, next []string) bool {
	split := func(list []string) (pos, neg []string) {
		for _, p := range list {
			if strings.HasPrefix(p, "!") {
				neg = append(neg, p)
			} else {
				pos = append(pos, p)
			}
		}
		return pos, neg
	}
	missing := func(from, in []string) bool {
		return slices.ContainsFunc(from, func(p string) bool { return !slices.Contains(in, p) })
	}
	oldPos, oldNeg := split(old)
	nextPos, nextNeg := split(next)
	return missing(oldNeg, nextNeg) || len(oldPos) > 0 && (len(nextPos) == 0 || missing(nextPos, oldPos))
}

// holdTrigger moves the trigger to the last write. A new or repointed source is
// connected as manual, and so is one that moves while its settings change.
func (w *sourceWrite) holdTrigger(cur *wireGitSource, repoChanged, moved bool) {
	declared, _ := w.settings["trigger_mode"].(string)
	w.parked = cur == nil || repoChanged || moved && (len(w.settings) > 0 || w.previews != nil)
	if !w.parked {
		// Turning automatic deploys off needs no gate first.
		if declared != "" && declared != spec.TriggerModeManual {
			delete(w.settings, "trigger_mode")
			w.trigger = declared
		}
		return
	}
	delete(w.settings, "trigger_mode")
	w.connect["trigger_mode"] = spec.TriggerModeManual
	if declared == "" && cur != nil {
		declared = cur.TriggerMode
	}
	if declared = cmp.Or(declared, spec.TriggerModePush); declared != spec.TriggerModeManual {
		w.trigger = declared
	}
}

// markSource names what a reader has to notice, and drops a build the server would refuse.
func (p *planner) markSource(r *Resource, w *sourceWrite, repo string, live *liveApp, repoChanged bool) {
	if live == nil {
		return
	}
	pending := spec.IsPendingImage(live.wire.Image)
	w.noRestart = pending
	switch {
	case repoChanged:
		old, _ := withoutUserinfo(live.source.RepoURL)
		w.mark = fmt.Sprintf("changes the repository of a live app from %s to %s; access saved for the old repository is removed", old, repo)
	case live.source == nil && !pending:
		w.mark = fmt.Sprintf("connects a live app to %s; its next deploys are built from that repository instead of the image it runs now", repo)
	}
	if w.mark != "" {
		w.weak.connect = append(w.weak.connect, w.mark)
	}
	switch {
	case w.rebuild && p.st.envsByID[live.wire.EnvironmentID].Protected:
		w.rebuild = false
		r.Warnings = append(r.Warnings, "the app is in a protected environment, so apply saves the change but starts no build; it takes effect with the next approved deploy")
	case w.rebuild:
		w.noRestart = true
	case pending:
		r.Warnings = append(r.Warnings, fmt.Sprintf("app %s has no built image yet; if no build is running, start one with apps git-source deploy %s", r.Name, r.Name))
	}
}

// resolveConnection turns the declared label into an id, or "" when nothing
// about the connection has to be written.
func (p *planner) resolveConnection(r *Resource, want sourceFields, cur *wireGitSource, repoChanged bool) (id string, ok bool) {
	if want.Connection == "" {
		if repoChanged && cur.ConnectionID != "" {
			p.failCode(r, CodeGitSourceRefused, "app %s uses a git connection and its repository changes; name the connection for the new repository in source.connection", r.Name)
			return "", false
		}
		return "", true
	}
	if cur != nil && !repoChanged && cur.connectionLabel() == want.Connection {
		return "", true
	}
	if err, denied := p.st.denied[keyGitConnections]; denied {
		p.failCode(r, CodePermissionDenied, "git connections cannot be read to check %q: %v", want.Connection, err)
		return "", false
	}
	found := p.st.gitConns[want.Connection]
	switch {
	case len(found) == 0:
		p.failCode(r, CodeGitConnectionNotFound, "git connection %q does not exist; connect the account first in the git settings", want.Connection)
		return "", false
	case len(found) > 1:
		p.failCode(r, CodeGitConnectionNotFound, "more than one git connection is named %q; rename one so the name is clear", want.Connection)
		return "", false
	case !repoOnInstance(want.Repository, found[0].InstanceURL):
		p.failCode(r, CodeGitSourceRefused, "git connection %q belongs to another host than the repository; its login is only sent to its own host", want.Connection)
		return "", false
	}
	if !found[0].Authorized {
		r.Warnings = append(r.Warnings, fmt.Sprintf("git connection %q is not signed in, so a private repository cannot be cloned until it is", want.Connection))
	}
	return found[0].ID, true
}

// syncSource saves the repository and its settings. It starts nothing.
func (x *executor) syncSource(ctx context.Context, app string, w *sourceWrite) error {
	if w == nil {
		return nil
	}
	base := "/api/v1/apps/" + esc(app)
	if w.connect != nil {
		if err := x.do(ctx, http.MethodPut, base+"/git-source?keep_unset=true", w.connect, nil); err != nil {
			return fmt.Errorf("connect the repository: %w", err)
		}
		w.connected = true
		x.weakened = append(x.weakened, w.weak.connect...)
	}
	if w.inputs != nil {
		if err := x.do(ctx, http.MethodPut, base+"/git-source/build-args", w.inputs, nil); err != nil {
			return fmt.Errorf("save the build arguments: %w", err)
		}
	}
	if err := x.syncSourceSettings(ctx, base, w); err != nil {
		if w.parked && w.trigger != "" {
			return fmt.Errorf("%w; until this is fixed the source stays on trigger manual and no push deploys, set source.trigger to %s and apply again", err, w.trigger)
		}
		return err
	}
	return nil
}

func (x *executor) syncSourceSettings(ctx context.Context, base string, w *sourceWrite) error {
	if len(w.settings) > 0 {
		if err := x.do(ctx, http.MethodPut, base+"/git-source/deploy-settings", w.settings, nil); err != nil {
			return fmt.Errorf("save the repository deploy settings: %w", err)
		}
		x.weakened = append(x.weakened, w.weak.settings...)
	}
	if w.previews != nil {
		if err := x.do(ctx, http.MethodPut, base+"/preview-settings", map[string]any{"enabled": *w.previews}, nil); err != nil {
			return fmt.Errorf("save the preview setting: %w", err)
		}
		x.weakened = append(x.weakened, w.weak.previews...)
	}
	_, repo := w.connect["repo_url"]
	_, conn := w.connect["connection_id"]
	if repo || conn {
		// The provider's own refusal is stored on the source and shown there.
		if err := x.do(ctx, http.MethodPost, base+"/git-source/webhook/register", nil, nil); err != nil {
			return fmt.Errorf("register the push webhook: %w", err)
		}
	}
	if w.trigger != "" {
		if err := x.do(ctx, http.MethodPut, base+"/git-source/deploy-settings", map[string]any{"trigger_mode": w.trigger}, nil); err != nil {
			return fmt.Errorf("save the deploy trigger: %w", err)
		}
		x.weakened = append(x.weakened, w.weak.trigger...)
	}
	return nil
}

// unbuilt adds to a later failure that the saved repository change still needs
// its build: the next plan sees no difference and would not start one.
func (w *sourceWrite) unbuilt(app string, noDeploy bool, err error) error {
	if w == nil || !w.connected || !w.rebuild || noDeploy {
		return err
	}
	return fmt.Errorf("%w; the repository change is saved but not built, and the next apply will not build it: start it with apps git-source deploy %s", err, app)
}

// startBuild builds the branch head once the app, its env and its jobs are saved.
func (x *executor) startBuild(ctx context.Context, app string, w *sourceWrite) error {
	if w == nil || !w.rebuild || x.opts.NoDeploy {
		return nil
	}
	if err := x.do(ctx, http.MethodPost, "/api/v1/apps/"+esc(app)+"/git-source/deploy", nil, nil); err != nil {
		return fmt.Errorf("the app and its repository are saved, but the build did not start: %w; start it with apps git-source deploy %s", err, app)
	}
	return nil
}

type noRestartKey struct{}

// withoutRestart keeps env and file changes from restarting an app a build replaces anyway.
func (w *sourceWrite) withoutRestart(ctx context.Context) context.Context {
	if w == nil || !w.noRestart {
		return ctx
	}
	return context.WithValue(ctx, noRestartKey{}, true)
}

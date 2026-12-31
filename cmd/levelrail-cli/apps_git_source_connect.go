package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func isAPINotFound(err error) bool {
	var apiErr *apiclient.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

func noGitSourceHint(prog, name string) string {
	return fmt.Sprintf("\n%[2]s has no git source yet (deployed from an image, an upload or not at all). Attach one without recreating the app:\n"+
		"  %[1]s apps git-source plan %[2]s --repo https://github.com/org/repo   preview what is kept and the suggested build\n"+
		"  %[1]s apps git-source set %[2]s --repo https://github.com/org/repo --branch main --deploy\n", prog, name)
}

func runAppsGitSourcePlan(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source plan", "print the plan as JSON to stdout and nothing else", stderr)
	var repoURL, branch, connectionID string
	fs.StringVar(&repoURL, "repo", "", "repo URL to preview; empty shows only what the app keeps")
	fs.StringVar(&repoURL, "repo-url", "", "alias for --repo")
	fs.StringVar(&branch, "branch", "", "branch to read (default: the server's default branch)")
	fs.StringVar(&connectionID, "connection", "", "provider connection id whose token reads a private repo (see \"git-connections list\")")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %[1]s apps git-source plan <name> [--repo URL --branch B --connection ID] [flags]\n\nPreviews attaching a repo to an existing app: its current source, the env,\ndomains and volumes that stay, the other services of the app and the\nsuggested build. Changes nothing.\n\nExamples:\n  %[1]s apps git-source plan web --repo https://github.com/org/web\n  %[1]s apps git-source plan web --repo https://gitlab.com/org/private --connection gc_123\n  %[1]s apps git-source plan web -o json\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps git-source plan", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	plan, err := client.PlanGitSource(context.Background(), name, apiclient.GitSourcePlanOptions{RepoURL: repoURL, Branch: branch, ConnectionID: connectionID})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plan git source for app %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, plan, func() { printGitSourcePlan(stdout, prog, plan) })
}

func printGitSourcePlan(out io.Writer, prog string, p apiclient.GitSourcePlan) {
	_, _ = fmt.Fprintf(out, "app:            %s\n", p.App)
	_, _ = fmt.Fprintf(out, "current source: %s\n", p.CurrentSource)
	if p.CurrentRepo != "" {
		_, _ = fmt.Fprintf(out, "current repo:   %s\n", p.CurrentRepo)
	}
	if p.Preserved.RunningImage != "" {
		_, _ = fmt.Fprintf(out, "running image:  %s (serves until the first build succeeds, stays in history for rollback)\n", p.Preserved.RunningImage)
	}
	_, _ = fmt.Fprintf(out, "kept:           %d env vars, %d secrets, %d domains, %d volumes\n", p.Preserved.EnvVars, p.Preserved.SecretEnv, len(p.Preserved.Domains), len(p.Preserved.Volumes))
	if s := p.Suggestion; s != nil {
		_, _ = fmt.Fprintf(out, "suggested:      build_type=%s", s.BuildType)
		for _, kv := range [][2]string{{"base_directory", s.BaseDirectory}, {"build_path", s.BuildPath}, {"build_command", s.BuildCommand}, {"publish_dir", s.PublishDir}, {"framework", s.Framework}} {
			if kv[1] != "" {
				_, _ = fmt.Fprintf(out, " %s=%q", kv[0], kv[1])
			}
		}
		_, _ = fmt.Fprintln(out)
	}
	if p.DetectError != "" {
		_, _ = fmt.Fprintf(out, "detect:         %s, pick the build by hand or pass --token-secret on set for a private repo\n", p.DetectError)
	}
	if len(p.Warnings) > 0 {
		_, _ = fmt.Fprintf(out, "notes:          %s\n", strings.Join(p.Warnings, ", "))
	}
	for _, m := range p.Group {
		_, _ = fmt.Fprintf(out, "also in app:    %s (%s): %s\n", m.Name, m.CurrentSource, strings.ReplaceAll(m.Effect, "_", " "))
	}
	if s := p.Suggestion; s != nil && p.Branch != "" {
		_, _ = fmt.Fprintf(out, "next:           %s apps git-source set %s --repo <url> --branch %s --build-pack %s --deploy\n", prog, p.App, p.Branch, s.BuildType)
	}
}

func runAppsGitSourceDeploy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source deploy", "print the result as JSON to stdout and nothing else", stderr)
	var branch string
	fs.StringVar(&branch, "branch", "", "branch to build (default: the connected branch)")
	wait := registerGitDeployWait(fs)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %[1]s apps git-source deploy <name> [--branch B] [flags]\n\nBuilds the newest commit of the connected branch and deploys it. The running\nimage keeps serving until the build succeeds. Waits for the result, with the\nexit codes of \"apps deploys wait\"; --wait=false returns once the build starts.\n\nExamples:\n  %[1]s apps git-source deploy web\n  %[1]s apps git-source deploy web --branch release --wait=false\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps git-source deploy", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if !*wait.on {
		res, err := client.DeployGitSource(context.Background(), name, branch)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy git source for app %q: %w", name, err))
		}
		return writeResult(stdout, stderr, of, res, func() { _, _ = fmt.Fprint(stdout, gitSourceDeployStartedMsg(res)) })
	}
	timeout, err := parseOpTimeout(*wait.timeout)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	w := &deployWaiter{prog: prog, client: client, name: name, timeout: timeout, stdout: stdout, stderr: stderr, jsonOut: jsonOut, of: of, lookupEnv: lookupEnv}
	out, code, err := deployGitSourceAndWait(w, branch)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if werr := writeResult(stdout, stderr, of, out, func() { printGitDeployOutcome(stdout, out, timeout) }); werr != exitOK {
		return werr
	}
	return code
}

func gitSourceDeployStartedMsg(res apiclient.GitSourceDeployResult) string {
	return fmt.Sprintf("build started for %s from branch %s; the current version serves until it succeeds\n", res.App, res.Branch)
}

type gitDeployWaitFlags struct {
	on      *bool
	timeout *string
}

func registerGitDeployWait(fs *flag.FlagSet) gitDeployWaitFlags {
	return gitDeployWaitFlags{
		on:      fs.Bool("wait", true, "block until the deploy finishes and exit with its result; --wait=false returns once the build starts"),
		timeout: fs.String("timeout", "10m", "with --wait, give up after this long"),
	}
}

// deployGitSourceAndWait triggers a build and follows the attempt it creates. The newest
// attempt is noted first so an earlier result is never reported as this one's.
func deployGitSourceAndWait(w *deployWaiter, branch string) (deploysWaitResult, int, error) {
	ctx := context.Background()
	prior, _, err := w.client.ListDeployAttemptsPage(ctx, w.name, apiclient.DeployAttemptFilter{Limit: 1})
	if err != nil {
		return deploysWaitResult{}, exitCodeForError(err), fmt.Errorf("list deploys of app %q, no build was started (--wait=false skips waiting): %w", w.name, err)
	}
	priorID := ""
	if len(prior) > 0 {
		priorID = prior[0].ID
	}
	siblings, fanout, err := notePriorSiblingDeploys(ctx, w)
	if err != nil {
		return deploysWaitResult{}, exitCodeForError(err), fmt.Errorf("read the git source of app %q, no build was started (--wait=false skips waiting): %w", w.name, err)
	}
	res, err := w.client.DeployGitSource(ctx, w.name, branch)
	if err != nil {
		return deploysWaitResult{}, exitCodeForError(err), fmt.Errorf("deploy git source for app %q: %w", w.name, err)
	}
	start := time.Now()
	msgOut := w.stderr
	if w.human() {
		msgOut = w.stdout
	}
	_, _ = fmt.Fprint(msgOut, gitSourceDeployStartedMsg(res))
	name, id, left, ok := awaitFirstDeploy(w, priorID, fanout)
	if !ok {
		return deploysWaitResult{App: w.name, Status: "timeout"}, exitDeployTimeout, nil
	}
	out, code, err := resolveDeployWait(w.prog, w.client, deployWaitTarget{name: name, deployID: id, timeout: left, poll: deployWaitPoll}, w.stderr, w.lookupEnv)
	if err != nil {
		return out, code, err
	}
	switch {
	case name == w.name:
	case code != exitOK:
		_, _ = fmt.Fprintf(w.stderr, "%s: service %q was not deployed: deploy %s ended %s %s\n", w.prog, name, out.DeployID, out.Status, out.Deploy.OutcomeReason)
	default:
		_, _ = fmt.Fprintf(w.stderr, "%s: service %q deployed: deploy %s ended %s\n", w.prog, name, out.DeployID, out.Status)
	}
	if code == exitOK {
		code = waitSiblingDeploys(w, siblings, start)
	}
	if fanout != nil {
		code = worseDeployExit(code, waitFanoutDeploys(w, fanout, name, code == exitOK, start))
	}
	return out, code, nil
}

// siblingDeploy is a sibling service of a git source and its newest attempt before the build.
type siblingDeploy struct {
	name, priorID string
	listErr       error
}

// notePriorSiblingDeploys lists the services the same build also redeploys. No git source yet means none.
// The second result is nil when the source cannot fan out into <app>-* services.
func notePriorSiblingDeploys(ctx context.Context, w *deployWaiter) ([]siblingDeploy, *fanoutDeploys, error) {
	gs, err := w.client.GetGitSource(ctx, w.name)
	if isAPINotFound(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var out []siblingDeploy
	for _, name := range slices.Sorted(maps.Keys(gs.AdditionalServices)) {
		s := siblingDeploy{name: name}
		prior, _, err := w.client.ListDeployAttemptsPage(ctx, name, apiclient.DeployAttemptFilter{Limit: 1})
		s.listErr = err
		if len(prior) > 0 {
			s.priorID = prior[0].ID
		}
		out = append(out, s)
	}
	if len(out) > 0 {
		return out, nil, nil
	}
	fanout, err := notePriorFanoutDeploys(ctx, w, gs.Services)
	return nil, fanout, err
}

// fanoutDeploys is the app's <app>-* services before the build.
type fanoutDeploys struct {
	app, owner string
	// prior is each service's newest attempt, so an old result is never reported.
	prior map[string]string
	// declared are the services the git source names, which must each get an attempt.
	declared []string
}

func notePriorFanoutDeploys(ctx context.Context, w *deployWaiter, services map[string]json.RawMessage) (*fanoutDeploys, error) {
	f := &fanoutDeploys{app: w.name, owner: w.name, prior: map[string]string{}}
	group, err := w.client.GetAppGroup(ctx, w.name)
	if err != nil && !isAPINotFound(err) {
		return nil, err
	}
	if group.AppID != "" {
		f.app = group.AppID
	}
	for _, key := range slices.Sorted(maps.Keys(services)) {
		var svc struct {
			Build struct {
				Type string `json:"type"`
			} `json:"build"`
		}
		if err := json.Unmarshal(services[key], &svc); err != nil {
			return nil, fmt.Errorf("read service %q: %w", key, err)
		}
		// A static site has no service record, and a compose key expands into other names.
		if name := f.app + "-" + key; name != f.owner && svc.Build.Type != "static" && svc.Build.Type != "compose" {
			f.declared = append(f.declared, name)
		}
	}
	names, err := f.services(ctx, w.client)
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Concat(names, f.declared) {
		if f.prior[name], err = newestDeployID(ctx, w.client, name); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// services lists the other services in the owner's app group, so an unrelated app sharing the name prefix is left out.
func (f *fanoutDeploys) services(ctx context.Context, client *apiclient.Client) ([]string, error) {
	group, err := client.GetAppGroup(ctx, f.owner)
	if err != nil && !isAPINotFound(err) {
		return nil, err
	}
	var out []string
	for _, s := range group.Services {
		if s.Name != f.owner {
			out = append(out, s.Name)
		}
	}
	slices.Sort(out)
	return out, nil
}

// started lists the services, not in seen, that have an attempt newer than the snapshot.
func (f *fanoutDeploys) started(ctx context.Context, client *apiclient.Client, seen map[string]bool) ([]siblingDeploy, error) {
	names, err := f.services(ctx, client)
	if err != nil {
		return nil, err
	}
	names = slices.Concat(names, f.declared)
	slices.Sort(names)
	var out []siblingDeploy
	for _, name := range slices.Compact(names) {
		if seen[name] {
			continue
		}
		id, err := newestDeployID(ctx, client, name)
		if err != nil {
			return nil, err
		}
		if id != "" && id != f.prior[name] {
			out = append(out, siblingDeploy{name: name, priorID: f.prior[name]})
		}
	}
	return out, nil
}

// newestDeployID is empty for a service with no attempt, or no record yet.
func newestDeployID(ctx context.Context, client *apiclient.Client, name string) (string, error) {
	rows, _, err := client.ListDeployAttemptsPage(ctx, name, apiclient.DeployAttemptFilter{Limit: 1})
	if isAPINotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the last deploy of %q: %w", name, err)
	}
	if len(rows) == 0 {
		return "", nil
	}
	return rows[0].ID, nil
}

// awaitFirstDeploy waits for the first new attempt to follow. An app whose services all fan out
// records none on the owner, so theirs count too.
func awaitFirstDeploy(w *deployWaiter, priorID string, f *fanoutDeploys) (string, string, time.Duration, bool) {
	if f == nil || strings.HasPrefix(w.name, f.app+"-") {
		id, left, ok := w.awaitNewer(priorID)
		return w.name, id, left, ok
	}
	ctx, cancel := context.WithTimeout(context.Background(), w.timeout)
	defer cancel()
	start := time.Now()
	left := func() time.Duration { return max(w.timeout-time.Since(start), time.Second) }
	for {
		if id, err := newestDeployID(ctx, w.client, w.name); err == nil && id != "" && id != priorID {
			return w.name, id, left(), true
		}
		if started, err := f.started(ctx, w.client, nil); err == nil && len(started) > 0 {
			id, err := newestDeployID(ctx, w.client, started[0].name)
			if err == nil {
				return started[0].name, id, left(), true
			}
		}
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintf(w.stderr, "timed out after %s waiting for a new deploy of %q to appear\n", w.timeout, w.name)
			return "", "", 0, false
		case <-time.After(deployWaitPoll):
		}
	}
}

// waitFanoutDeploys waits for every fanned-out service the build started, then for any declared
// one still missing. Services deploy one by one, so it looks once more before it stops.
func waitFanoutDeploys(w *deployWaiter, f *fanoutDeploys, waited string, healthy bool, start time.Time) int {
	worst := exitOK
	seen := map[string]bool{waited: true}
	for settled := false; ; {
		started, err := f.started(context.Background(), w.client, seen)
		if err != nil {
			_, _ = fmt.Fprintf(w.stderr, "%s: could not check the services of %q: %v\n", w.prog, f.app, err)
			return exitCodeForError(err)
		}
		if len(started) == 0 {
			if settled {
				break
			}
			settled = true
			time.Sleep(deployWaitPoll)
			continue
		}
		settled = false
		for _, s := range started {
			seen[s.name] = true
		}
		worst = worseDeployExit(worst, waitSiblingDeploys(w, started, start))
	}
	// A build refused as a whole records only the owner's failure, so nothing else will appear.
	if !healthy && waited == w.name && len(seen) == 1 {
		return worst
	}
	var missing []siblingDeploy
	for _, name := range f.declared {
		if !seen[name] {
			missing = append(missing, siblingDeploy{name: name, priorID: f.prior[name]})
		}
	}
	return worseDeployExit(worst, waitSiblingDeploys(w, missing, start))
}

// worseDeployExit keeps the first failure, unless a later one is an unhealthy deploy.
func worseDeployExit(a, b int) int {
	if a == exitOK || b == exitDeployNotHealthy {
		return b
	}
	return a
}

// waitSiblingDeploys waits for each sibling's new attempt and names every one that did not end healthy.
func waitSiblingDeploys(w *deployWaiter, siblings []siblingDeploy, start time.Time) int {
	worst := exitOK
	fail := func(code int, format string, args ...any) {
		_, _ = fmt.Fprintf(w.stderr, "%s: "+format+"\n", append([]any{w.prog}, args...)...)
		worst = worseDeployExit(worst, code)
	}
	for _, s := range siblings {
		if s.listErr != nil {
			fail(exitCodeForError(s.listErr), "could not check service %q: %v", s.name, s.listErr)
			continue
		}
		next := *w
		next.name, next.timeout = s.name, max(w.timeout-time.Since(start), time.Second)
		id, left, ok := next.awaitNewer(s.priorID)
		if !ok {
			fail(exitDeployTimeout, "service %q was not deployed: no new deploy appeared (a locked service is skipped)", s.name)
			continue
		}
		out, code, err := resolveDeployWait(w.prog, w.client, deployWaitTarget{name: s.name, deployID: id, timeout: left, poll: deployWaitPoll}, w.stderr, w.lookupEnv)
		switch {
		case err != nil:
			fail(code, "could not check service %q: %v", s.name, err)
		case code != exitOK:
			fail(code, "service %q was not deployed: deploy %s ended %s %s", s.name, out.DeployID, out.Status, out.Deploy.OutcomeReason)
		default:
			// Named too, so a partial failure shows which siblings did come up.
			_, _ = fmt.Fprintf(w.stderr, "%s: service %q deployed: deploy %s ended %s\n", w.prog, s.name, out.DeployID, out.Status)
		}
	}
	return worst
}

// printGitDeployOutcome skips the result line when no attempt appeared, which stderr already said.
func printGitDeployOutcome(out io.Writer, r deploysWaitResult, timeout time.Duration) {
	if r.DeployID != "" {
		printDeploysWaitHuman(out, r, timeout.String())
	}
}

// gitSourceSetDocument is set --deploy's single machine document: the git source plus how its deploy ended.
type gitSourceSetDocument struct {
	gitSourceResource
	Deploy      *deploysWaitResult `json:"deploy,omitempty"`
	DeployError string             `json:"deploy_error,omitempty"`
}

// startGitSourceDeploy is set --deploy --wait=false: set already printed its
// own document, so JSON mode only notes the build on stderr.
func startGitSourceDeploy(client *Client, name, branch string, stdout, stderr io.Writer, jsonOut bool) int {
	res, err := client.DeployGitSource(context.Background(), name, branch)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy git source for app %q: %w", name, err))
	}
	msg := gitSourceDeployStartedMsg(res)
	if jsonOut {
		_, _ = fmt.Fprint(stderr, msg)
		return exitOK
	}
	_, _ = fmt.Fprint(stdout, msg)
	return exitOK
}

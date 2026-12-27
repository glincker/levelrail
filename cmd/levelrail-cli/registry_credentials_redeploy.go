package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/failure"
)

const (
	redeploySkipped    = "skipped"
	redeployFailed     = "failed"
	redeployNotChecked = "not_checked"

	unprovenLoginFailure = "unproven_login_failure"
)

type redeployFlags struct{ redeploy, yes, dryRun bool }

func (f *redeployFlags) register(fs *flag.FlagSet) {
	// ref: f58444f04778
	fs.BoolVar(&f.redeploy, "redeploy-failed", false, "test the login, then redeploy the apps whose deploy failed on it")
	fs.BoolVar(&f.yes, "yes", false, "with --redeploy-failed: redeploy the listed apps without asking")
	fs.BoolVar(&f.dryRun, "dry-run", false, "with --redeploy-failed: list the apps and change nothing, the login included")
}

func (f redeployFlags) validate() error {
	if !f.redeploy && (f.yes || f.dryRun) {
		return newValidationError("--yes and --dry-run need --redeploy-failed")
	}
	return nil
}

type loginFailure struct {
	attempt    apiclient.DeployAttemptResource
	currentRef string
}

type loginImpact struct {
	// redeploy failed on the login and have an image that exists to run again.
	redeploy []loginFailure
	// listed are reported and never redeployed.
	listed []actionResult
	used   int
}

// storedDeployStatus is the recorded status; GetDeploy derives Status from the rollout.
func storedDeployStatus(a apiclient.DeployAttemptResource) string {
	if a.Phase != "" {
		return a.Phase
	}
	return a.Status
}

// latestFailure reads an app's newest deploy. The per-app read is the only one that
// classifies a pull that failed during rollout; /deploys/failed does not list those.
func latestFailure(ctx context.Context, c *Client, app string) (apiclient.DeployAttemptResource, string, error) {
	a, err := c.GetDeploy(ctx, app, "latest")
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return a, "", nil
	}
	if err != nil {
		return a, "", err
	}
	if a.Failure == nil || (a.Outcome != "failed" && a.Outcome != "refused") {
		return a, "", nil
	}
	code := a.Failure.Code
	// The code also matches app log text; only the server's pull flag earns a redeploy.
	if code == failure.CodeRegistryAuthFailed && !a.RegistryPullDenied {
		code = unprovenLoginFailure
	}
	return a, code, nil
}

func registryLoginImpact(ctx context.Context, c *Client, prog, id string) (loginImpact, error) {
	var out loginImpact
	usage, err := c.GetRegistryCredentialUsage(ctx, id)
	if err != nil {
		return out, fmt.Errorf("list apps using the registry credential: %w", err)
	}
	out.used = len(usage.Services)
	for _, app := range usage.Services {
		arg := attention.ShellArg(app)
		a, code, err := latestFailure(ctx, c, app)
		if err != nil {
			out.listed = append(out.listed, actionResult{ID: app, Status: redeployNotChecked, Detail: err.Error(), Next: prog + " apps diagnose " + arg})
			continue
		}
		switch code {
		case unprovenLoginFailure:
			out.listed = append(out.listed, actionResult{ID: app, Status: redeploySkipped,
				Detail: "nothing shows the image pull was refused", Next: prog + " apps diagnose " + arg})
		case failure.CodeImagePullFailed:
			out.listed = append(out.listed, actionResult{ID: app, Status: redeploySkipped,
				Detail: "the image could not be pulled, which can be a wrong tag", Next: prog + " apps diagnose " + arg})
		case failure.CodeRegistryAuthFailed:
			// A build that failed never produced its image, so only a rebuild helps.
			if a.Image == "" || (storedDeployStatus(a) != "succeeded" && a.Source != "image") {
				out.listed = append(out.listed, actionResult{ID: app, Status: redeploySkipped,
					Detail: "the build failed on the login and has to be rebuilt", Next: prog + " builds retry " + attention.ShellArg(a.ID)})
				continue
			}
			current, err := c.GetApp(ctx, app)
			if err != nil {
				out.listed = append(out.listed, actionResult{ID: app, Status: redeployNotChecked, Detail: err.Error(), Next: prog + " apps diagnose " + arg})
				continue
			}
			out.redeploy = append(out.redeploy, loginFailure{attempt: a, currentRef: current.Image})
		}
	}
	return out, nil
}

func (i loginImpact) print(w io.Writer) {
	if i.used == 0 {
		_, _ = fmt.Fprintln(w, "no app has this credential attached (apps matched to it by registry host are not listed)")
		return
	}
	_, _ = fmt.Fprintf(w, "%d app(s) use this credential, %d to redeploy after a login failure\n", i.used, len(i.redeploy))
	for _, p := range i.redeploy {
		_, _ = fmt.Fprintf(w, "  %s\n    image now:    %s\n    image to run: %s\n", p.attempt.ServiceName, orDash(p.currentRef), p.attempt.Image)
	}
	for _, r := range i.listed {
		_, _ = fmt.Fprintf(w, "  %s: %s: %s\n    next: %s\n", r.ID, r.Status, r.Detail, r.Next)
	}
}

// hintRegistryRedeploy is best effort: the credential is already saved.
func hintRegistryRedeploy(ctx context.Context, c *Client, prog, id, command string, stderr io.Writer) {
	impact, err := registryLoginImpact(ctx, c, prog, id)
	if err != nil || len(impact.redeploy)+len(impact.listed) == 0 {
		return
	}
	impact.print(stderr)
	if len(impact.redeploy) > 0 {
		_, _ = fmt.Fprintf(stderr, "to redeploy them: %s\n", command)
	}
}

// redeployAfterLoginFix tests the saved login, shows the plan and redeploys one app at a time.
func redeployAfterLoginFix(ctx context.Context, c *Client, prog, id string, f redeployFlags, stderr io.Writer) ([]actionResult, error) {
	if !f.dryRun {
		if err := c.TestRegistryCredential(ctx, id); err != nil {
			return nil, fmt.Errorf("the login test failed, nothing was redeployed: %w", err)
		}
	}
	impact, err := registryLoginImpact(ctx, c, prog, id)
	if err != nil {
		return nil, err
	}
	impact.print(stderr)
	results := impact.listed
	if f.dryRun {
		for _, p := range impact.redeploy {
			results = append(results, actionResult{ID: p.attempt.ServiceName, Status: actionDryRun, Detail: "nothing changed"})
		}
		return results, nil
	}
	if len(impact.redeploy) == 0 {
		return results, nil
	}
	if err := confirmAction(stdinSource, stderr, fmt.Sprintf("redeploy %d app(s)", len(impact.redeploy)), f.yes, "--yes"); err != nil {
		return nil, err
	}
	for _, p := range impact.redeploy {
		r := redeployOne(ctx, c, prog, p, stderr)
		_, _ = fmt.Fprintf(stderr, "%s: %s: %s\n", r.ID, r.Status, r.Detail)
		results = append(results, r)
	}
	return results, nil
}

// redeployOne redeploys only what the confirmed plan showed.
func redeployOne(ctx context.Context, c *Client, prog string, p loginFailure, stderr io.Writer) actionResult {
	app := p.attempt.ServiceName
	next := prog + " apps diagnose " + attention.ShellArg(app)
	now, code, err := latestFailure(ctx, c, app)
	if err != nil {
		return actionResult{ID: app, Status: redeployFailed, Detail: err.Error(), Next: next}
	}
	current, err := c.GetApp(ctx, app)
	if err != nil {
		return actionResult{ID: app, Status: redeployFailed, Detail: err.Error(), Next: next}
	}
	if code != failure.CodeRegistryAuthFailed || now.ID != p.attempt.ID || current.Image != p.currentRef {
		return actionResult{ID: app, Status: redeploySkipped, Detail: "it changed since the plan was shown", Next: next}
	}
	out, _, err := retryFailedDeploy(ctx, c, prog, stderr, app, apiclient.FailedDeployResource{DeployAttemptResource: p.attempt}, false, true, "")
	if err != nil {
		return actionResult{ID: app, Status: redeployFailed, Detail: err.Error(), Next: next}
	}
	r, ok := out.(actionResult)
	if !ok {
		return actionResult{ID: app, Status: redeployFailed, Detail: "unexpected redeploy result", Next: next}
	}
	return r
}

// redeployExitCode is non-zero when any app failed or could not be checked.
func redeployExitCode(results []actionResult) int {
	for _, r := range results {
		if r.Status == redeployFailed || r.Status == redeployNotChecked {
			return exitAPIError
		}
	}
	return exitOK
}

type registryCredentialRedeployOutput struct {
	registryCredentialResource
	Redeploy []actionResult `json:"redeploy,omitempty"`
}

type cliOutput struct {
	stdout, stderr io.Writer
	format         outputFormat
	query          string
	json           bool
}

// finishRegistryLoginChange reports the saved credential, then redeploys or says how to.
func finishRegistryLoginChange(ctx context.Context, c *Client, prog, id, hint, line string, saved registryCredentialResource, f redeployFlags, o cliOutput) int {
	render := func(v any, human string) int {
		if err := renderResult(o.stdout, o.format, o.query, v, func() { _, _ = fmt.Fprint(o.stdout, human) }); err != nil {
			_, _ = fmt.Fprintln(o.stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	if !f.redeploy {
		code := render(saved, line)
		if code == exitOK {
			hintRegistryRedeploy(ctx, c, prog, id, hint, o.stderr)
		}
		return code
	}
	_, _ = fmt.Fprint(o.stderr, line)
	results, err := redeployAfterLoginFix(ctx, c, prog, id, f, o.stderr)
	if err != nil {
		return reportError(o.stdout, o.stderr, o.json, err)
	}
	if code := render(registryCredentialRedeployOutput{saved, results}, line); code != exitOK {
		return code
	}
	return redeployExitCode(results)
}

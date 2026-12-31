package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/kit/untrusted"
)

// deployFixAsks decides whether the offer may prompt, a var so tests can stand in for a terminal.
var deployFixAsks = canAskEnv

// A failed build leaves the app on an older image, so redeploying it would prove nothing.
var deployFixBuildCodes = map[string]bool{
	failure.CodeDockerfileError: true, failure.CodeDependencyInstall: true, failure.CodeCompileError: true,
	failure.CodeBuildStepFailed: true, failure.CodeBuildConfigError: true, failure.CodeBuildOOM: true,
	failure.CodeBuildTimeout: true, failure.CodeLockfileOutOfSync: true, failure.CodeBuildEngineNoBuild: true,
	failure.CodeGitHostUnreachable: true, failure.CodeSourceNotCached: true, failure.CodeRegistryPushFailed: true,
	failure.CodeBuiltImageMissing: true,
}

// deployFixOffer is the one known fix for a deploy that just failed.
type deployFixOffer struct {
	prog, app, deployID string
	buildFailed         bool
	fix                 apiclient.DiagnosisFix
	// applicable means the change can be saved from here and redeployed on a yes.
	applicable bool
	command    string
}

// findDeployFix returns nil when the deploy did not fail or no confident fix is known.
// retry and dir are the command that takes new variables from a file, so no value lands on argv.
func findDeployFix(ctx context.Context, client *Client, prog, app, deployID, status, retry, dir string, named []string, f *apiclient.DeployFailure) *deployFixOffer {
	// ref: 0e728a360a82
	switch status {
	case apiclient.DeployOutcomeHealthy, apiclient.DeployOutcomeStopped, apiclient.DeployOutcomeInProgress, "timeout", "":
		return nil
	}
	d, err := client.DiagnoseApp(ctx, app, deployID)
	if err != nil {
		return nil // the failure itself is already printed, the offer is extra
	}
	fix, ok := pickDeployFix(d)
	if !ok {
		return nil
	}
	o := &deployFixOffer{prog: prog, app: app, deployID: deployID, fix: fix, buildFailed: f != nil && deployFixBuildCodes[f.Code]}
	diagnose := fmt.Sprintf("%s apps diagnose %s --deploy %s", prog, app, deployID)
	apply := fmt.Sprintf("%s --apply-fix %d", diagnose, fix.N)
	switch {
	case fix.Kind == "input":
		o.command = inputFixCommand(fix, diagnose, apply, retry, dir, named)
	case !writableFix(fix):
		o.command = diagnose
	case !fix.Redeploy:
		o.command = apply
	case o.canRedeploy(ctx, client) != nil:
		o.command = apply
	default:
		o.applicable, o.command = true, apply+" --redeploy"
	}
	return o
}

// pickDeployFix takes the first fix of the best ranked cause that is worth acting on.
func pickDeployFix(d apiclient.DiagnosisResource) (apiclient.DiagnosisFix, bool) {
	for _, c := range d.Causes {
		if c.Confidence != "high" && c.Confidence != "medium" {
			continue
		}
		for _, fx := range c.Fixes {
			if (fx.Kind == "patch" || fx.Kind == "input") && len(fx.Changes) > 0 {
				return fx, true
			}
		}
	}
	return apiclient.DiagnosisFix{}, false
}

func writableFix(fix apiclient.DiagnosisFix) bool {
	for _, ch := range fix.Changes {
		switch {
		case ch.NeedsInput:
			return false
		case ch.Field == "port", ch.Field == "resources.memory_bytes", ch.Field == "health.readiness.path", strings.HasPrefix(ch.Field, "env."):
		default:
			return false
		}
	}
	return len(fix.Changes) > 0
}

// inputFixCommand names the command for a fix that needs a value from the operator.
func inputFixCommand(fix apiclient.DiagnosisFix, diagnose, apply, retry, dir string, named []string) string {
	var names []string
	for _, ch := range fix.Changes {
		if name, ok := strings.CutPrefix(ch.Field, "env."); ok {
			names = append(names, untrusted.Clean(name))
		}
	}
	switch {
	case retry == "" && len(names) == len(fix.Changes):
		for _, n := range names {
			apply += " --input env." + n + "=VALUE"
		}
		return apply + " --redeploy"
	case len(names) == len(fix.Changes):
		// The directory goes last: flags after it would not be parsed.
		note := "put " + strings.Join(names, ", ") + " in that file"
		if len(named) > 0 {
			note += "; also pass again: " + strings.Join(named, ", ")
		}
		return fmt.Sprintf("%s --env-file PATH %s (%s)", retry, shellQuote(dir), note)
	case len(fix.Changes) == 1 && fix.Changes[0].Field == "command":
		return apply + " --input command=COMMAND --redeploy"
	}
	return diagnose
}

// retryFlags repeats the flags of this run that pick the target and settings. Flags that
// carry a credential or a variable come back in named, without their value.
func retryFlags(args []string) (flags string, named []string) {
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		if !strings.HasPrefix(args[i], "-") {
			continue
		}
		name, value, inline := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		kept := false
		switch name {
		case "profile", "api-url", "memory", "cpu", "replicas", "strategy", "domain", "image", "build-env", "include", "repo", "ref", "dockerfile":
			kept = true
		case "token", "env", "secret", "env-file":
		default:
			continue
		}
		if !inline && i+1 < len(args) {
			i++
			value = args[i]
		}
		key, val, _ := strings.Cut(value, "=")
		switch {
		case name == "token":
			named = append(named, "--token")
		case name == "env" || name == "secret" || (name == "build-env" && envLooksSecret(key, val)):
			named = append(named, "--"+name+" "+key)
		case name == "env-file":
			named = append(named, "--env-file "+shellQuote(value))
		case kept:
			if u, err := url.Parse(value); err == nil && u.User != nil && strings.HasPrefix(u.Scheme, "http") {
				u.User = nil // a token in the URL must not be printed
				value = u.String()
			}
			flags += " --" + name + " " + shellQuote(value)
		}
	}
	return flags, named
}

// canRedeploy reports why redeploying the app's current image would not retry this failed attempt.
func (o *deployFixOffer) canRedeploy(ctx context.Context, client *Client) error {
	if o.buildFailed {
		return fmt.Errorf("the build failed, so there is no new image to redeploy")
	}
	latest, err := client.GetDeploy(ctx, o.app, "latest")
	if err != nil {
		return fmt.Errorf("read the newest deploy: %w", err)
	}
	if latest.ID != o.deployID {
		return fmt.Errorf("a newer deploy (%s) exists", latest.ID)
	}
	app, err := client.GetApp(ctx, o.app)
	if err != nil {
		return fmt.Errorf("read app: %w", err)
	}
	image := desiredImage(app)
	if latest.Image == "" || (image != latest.Image && !strings.HasPrefix(image, latest.Image+"@")) {
		return fmt.Errorf("the app is not on the image of the failed deploy")
	}
	return nil
}

// run asks, applies and follows one redeploy. It reports false when nothing was changed,
// so the caller keeps the exit code of the failed deploy. A nil stdin never asks.
func (o *deployFixOffer) run(ctx context.Context, client *Client, timeout time.Duration, stdin io.Reader, stdout, stderr io.Writer, notes []string) (int, bool) {
	_, _ = fmt.Fprintf(stderr, "\nFix: %s\n", untrusted.Clean(o.fix.Label))
	if !o.applicable || stdin == nil {
		_, _ = fmt.Fprintf(stderr, "run: %s\n", o.command)
		return 0, false
	}
	o.printChanges(stderr)
	_, _ = fmt.Fprint(stderr, "Apply and redeploy? [y/N] ")
	line, _ := readTyped(stdin)
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		_, _ = fmt.Fprintf(stderr, "nothing changed, apply it later with: %s\n", o.command)
		return 0, false
	}
	// The answer may come long after the diagnosis: check again, and the patch refuses changed old values.
	if err := o.canRedeploy(ctx, client); err != nil {
		_, _ = fmt.Fprintf(stderr, "nothing changed: %v\n", err)
		return 0, false
	}
	id, saved, err := o.saveAndRedeploy(ctx, client, nil, notes, stderr)
	switch {
	case err != nil && !saved:
		_, _ = fmt.Fprintf(stderr, "the fix was not applied: %v\n", err)
		return 0, false
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "the fix was saved, but the redeploy did not start: %v\n", err)
		return 0, false
	}
	// Never read the failed attempt's status as the result of the new one.
	if id == o.deployID {
		_, _ = fmt.Fprintf(stderr, "the fix was saved and a redeploy was requested, check it with: %s apps deploys show %s\n", o.prog, o.app)
		return 0, false
	}
	result := upResult{App: o.app, DeployID: id}
	if err := waitUpDeploy(ctx, client, &result, timeout, stderr, false); err != nil {
		_, _ = fmt.Fprintf(stderr, "redeploy %s started but could not be followed: %v\nfollow it with: %s\n", id, err, followHint(o.prog, o.app, id))
		return exitDeployTimeout, true
	}
	printUpWaitVerdict(stderr, o.prog, &result)
	if result.Status == apiclient.DeployOutcomeHealthy {
		printUpURL(stdout, stderr, o.prog, &result)
	}
	return upWaitExit(result.Status), true
}

// printChanges lists what the fix writes; values the operator supplies are not echoed.
func (o *deployFixOffer) printChanges(w io.Writer) {
	for _, ch := range o.fix.Changes {
		to := untrusted.Clean(ch.To)
		if ch.NeedsInput {
			to = "(your --input value, not shown)"
		}
		_, _ = fmt.Fprintf(w, "  %s: %s -> %s\n", untrusted.Clean(ch.Field), shownOldValue(ch), to)
	}
	if o.fix.Hint != "" {
		_, _ = fmt.Fprintf(w, "  %s\n", untrusted.Clean(o.fix.Hint))
	}
}

// saveAndRedeploy saves the fix and starts one redeploy; saved says whether the app changed.
func (o *deployFixOffer) saveAndRedeploy(ctx context.Context, client *Client, inputs map[string]string, notes []string, stderr io.Writer) (id string, saved bool, err error) {
	if _, err := client.ApplyDiagnosisFix(ctx, o.app, o.deployID, o.fix, inputs, false); err != nil {
		return "", false, err
	}
	for _, n := range notes {
		_, _ = fmt.Fprintf(stderr, "note: %s\n", n)
	}
	id, err = redeployAfterFix(ctx, client, o.app)
	return id, true, err
}

// shownOldValue keeps an existing variable's value off the screen, it may be a credential.
func shownOldValue(ch apiclient.DiagnosisChange) string {
	switch {
	case ch.From == "":
		return "(unset)"
	case strings.HasPrefix(ch.Field, "env."):
		return "(current value, not shown)"
	}
	return untrusted.Clean(ch.From)
}

// deployFixNotes warns when a file or flag would put the old value back.
func deployFixNotes(inf upInference, o *deployFixOffer) []string {
	var notes []string
	for _, ch := range o.fix.Changes {
		switch {
		case ch.Field == "port":
			if inf.Sources["port"] == srcFlag {
				notes = append(notes, fmt.Sprintf("you passed --port, use --port %s or drop it next time", ch.To))
			}
			if inf.FileSpec == nil {
				continue
			}
			if p := inf.FileSpec.Services[inf.Flags.service].Port; p > 0 && strconv.Itoa(p) != ch.To {
				notes = append(notes, fmt.Sprintf("%s still says \"port: %d\", change it to %s", filepath.Base(inf.SpecPath), p, ch.To))
			}
		case ch.Field == "resources.memory_bytes" && inf.Resources != nil:
			notes = append(notes, "your app spec or --memory sets a memory limit, raise it there or the next up puts the old one back")
		case strings.HasPrefix(ch.Field, "env."):
			if _, ok := inf.Env[strings.TrimPrefix(ch.Field, "env.")]; ok {
				notes = append(notes, fmt.Sprintf("%s is also set by your project files, update it there", strings.TrimPrefix(ch.Field, "env.")))
			}
		}
	}
	return notes
}

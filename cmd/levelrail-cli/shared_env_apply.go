package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/envredact"
)

type sharedApplyFlags struct {
	apply, yes bool
	timeout    time.Duration
}

func bindSharedApplyFlags(fs *flag.FlagSet) *sharedApplyFlags {
	// ref: d45574e220e5
	o := &sharedApplyFlags{}
	fs.BoolVar(&o.apply, "apply", false, "restart the apps that inherit the key, one at a time, and stop at the first that is not healthy")
	fs.BoolVar(&o.yes, "yes", false, "with --apply, do not ask before writing and restarting")
	fs.DurationVar(&o.timeout, "timeout", 0, "with --apply, how long each app may take to become healthy (default "+envRestartWaitTimeout+", then 10m)")
	return o
}

type sharedEnvChange struct {
	c              cliContext
	prog           string
	scope, id, key string
	secret, remove bool
	value          string
	write          func(cliContext) int
	of             outputFlags
}

// sharedKeyState is what the plan shows. It is compared again after the confirm.
type sharedKeyState struct {
	exists bool
	entry  apiclient.SharedEnvVarResource
	apps   []string
	hidden int
}

func (s sharedKeyState) same(o sharedKeyState) bool {
	return s.exists == o.exists && s.entry == o.entry && s.hidden == o.hidden && slices.Equal(s.apps, o.apps)
}

const (
	sharedAppRestarted    = "restarted"
	sharedAppStopped      = "skipped_stopped"
	sharedAppProtected    = "skipped_protected"
	sharedAppRefused      = "refused"
	sharedAppFailed       = "failed"
	sharedAppNotRestarted = "not_restarted"
)

type sharedAppResult struct {
	App    string `json:"app"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// sharedApplyResult never holds a value.
type sharedApplyResult struct {
	Key        string            `json:"key"`
	Saved      bool              `json:"saved"`
	Apps       []sharedAppResult `json:"apps"`
	HiddenApps int               `json:"hidden_apps"`
}

func (ch sharedEnvChange) usage() ([]string, int, error) {
	usage, err := ch.c.client.SharedEnvUsage(ch.c.ctx, ch.scope, ch.id, ch.key)
	if err != nil {
		return nil, 0, fmt.Errorf("list the apps that inherit %q: %w", ch.key, err)
	}
	for _, u := range usage {
		if u.Key == ch.key {
			return u.Apps, u.HiddenApps, nil
		}
	}
	return nil, 0, nil
}

func (ch sharedEnvChange) state() (sharedKeyState, error) {
	var s sharedKeyState
	vars, err := ch.c.client.ListSharedEnvAll(ch.c.ctx, ch.scope, ch.id)
	if err != nil {
		return s, fmt.Errorf("read current shared vars for %s %q: %w", ch.scope, ch.id, err)
	}
	for _, v := range vars {
		if v.Key == ch.key {
			s.exists, s.entry = true, v
		}
	}
	if s.exists {
		s.apps, s.hidden, err = ch.usage()
	}
	return s, err
}

// A plain write over a secret var would leave the secret in place or expose the value.
func (ch sharedEnvChange) refusePlainOverSecret(s sharedKeyState) error {
	if ch.remove || ch.secret || !s.exists || !s.entry.Secret {
		return nil
	}
	return newValidationError("%q is a secret var: run again with --secret, nothing was changed", ch.key)
}

// finish runs the change. Without --apply it writes and lists the apps left on the old value.
func (ch sharedEnvChange) finish(o *sharedApplyFlags, lookupEnv func(string) (string, bool)) int {
	if o.apply {
		return ch.applyAndRestart(o, lookupEnv)
	}
	if !ch.remove && !ch.secret {
		vars, err := ch.c.client.ListSharedEnvAll(ch.c.ctx, ch.scope, ch.id)
		if err != nil {
			return reportError(ch.c.stdout, ch.c.stderr, ch.c.jsonOut, fmt.Errorf("read current shared vars for %s %q: %w", ch.scope, ch.id, err))
		}
		for _, v := range vars {
			if v.Key != ch.key {
				continue
			}
			if err := ch.refusePlainOverSecret(sharedKeyState{exists: true, entry: v}); err != nil {
				return reportError(ch.c.stdout, ch.c.stderr, ch.c.jsonOut, err)
			}
		}
	}
	// A deleted key has no usage left, so it is read first.
	var apps []string
	var hidden int
	var err error
	if ch.remove {
		apps, hidden, err = ch.usage()
	}
	if code := ch.write(ch.c); code != exitOK {
		return code
	}
	if !ch.remove {
		apps, hidden, err = ch.usage()
	}
	res := sharedApplyResult{Key: ch.key, Saved: true, HiddenApps: hidden}
	if err == nil {
		res.Apps = make([]sharedAppResult, 0, len(apps))
		for _, a := range apps {
			res.Apps = append(res.Apps, sharedAppResult{App: a, Status: sharedAppNotRestarted})
		}
	} else {
		_, _ = fmt.Fprintf(ch.c.stderr, "%v\n", err)
	}
	if structuredOutput {
		ch.printBuildHint(ch.c.stderr)
	}
	return writeResult(ch.c.stdout, ch.c.stderr, ch.of, res, func() {
		if err == nil {
			ch.printNotRestarted(apps, hidden)
		}
	})
}

func (ch sharedEnvChange) printNotRestarted(apps []string, hidden int) {
	w := ch.c.stdout
	if len(apps) > 0 {
		_, _ = fmt.Fprintf(w, "%d app(s) inherit %s and were not restarted. To apply the change:\n", len(apps), ch.key)
		for _, a := range apps {
			_, _ = fmt.Fprintf(w, "  %s apps restart %s --wait\n", ch.prog, a)
		}
		if !ch.remove {
			_, _ = fmt.Fprintln(w, "or run this command again with --apply to restart them one at a time")
		}
	}
	if hidden > 0 {
		_, _ = fmt.Fprintf(w, "%d more app(s) you cannot read also inherit it\n", hidden)
	}
	ch.printBuildHint(w)
}

func (ch sharedEnvChange) printBuildHint(w io.Writer) {
	if strings.HasPrefix(ch.key, "NEXT_PUBLIC_") || strings.HasPrefix(ch.key, "VITE_") {
		_, _ = fmt.Fprintf(w, "%s is baked in at build time: a restart does not apply it, redeploy the apps that use it\n", ch.key)
	}
}

func (ch sharedEnvChange) printPlan(s sharedKeyState) {
	w := ch.c.stderr
	shown, _ := envredact.Value(ch.key, s.entry.Value, nil)
	old := fmt.Sprintf("%q", shown)
	if s.entry.Secret {
		old = "(secret, not shown)"
		if s.entry.UpdatedAt != "" {
			old = "(secret, not shown, stored " + s.entry.UpdatedAt + ")"
		}
	}
	shown, _ = envredact.Value(ch.key, ch.value, nil)
	next := fmt.Sprintf("%q", shown)
	if ch.secret {
		next = "(secret, not shown)"
	}
	switch {
	case ch.remove:
		_, _ = fmt.Fprintf(w, "delete %s from %s %q\n  old value: %s\n", ch.key, ch.scope, ch.id, old)
	case s.exists:
		_, _ = fmt.Fprintf(w, "replace %s in %s %q\n  old value: %s\n  new value: %s\n", ch.key, ch.scope, ch.id, old, next)
	default:
		_, _ = fmt.Fprintf(w, "add %s to %s %q\n  new value: %s\n  nothing is replaced; the apps that inherit it are listed after it is saved\n", ch.key, ch.scope, ch.id, next)
	}
	if s.exists {
		_, _ = fmt.Fprintf(w, "  restart one at a time: %s\n", appNames(s.apps))
		if s.hidden > 0 {
			_, _ = fmt.Fprintf(w, "  %d more app(s) you cannot read will not be restarted\n", s.hidden)
		}
	}
	_, _ = fmt.Fprintln(w, "  a restart also applies any other pending change of that app")
	ch.printBuildHint(w)
}

func appNames(apps []string) string {
	if len(apps) == 0 {
		return "no apps"
	}
	return strings.Join(apps, ", ")
}

func (ch sharedEnvChange) applyAndRestart(o *sharedApplyFlags, lookupEnv func(string) (string, bool)) int {
	c := ch.c
	fail := func(err error) int { return reportError(c.stdout, c.stderr, c.jsonOut, err) }
	before, err := ch.state()
	if err != nil {
		return fail(err)
	}
	if ch.remove {
		switch {
		case !before.exists:
			return fail(newValidationError("%s %q has no shared var %q, nothing was changed", ch.scope, ch.id, ch.key))
		case before.entry.Secret != ch.secret:
			return fail(newValidationError("%q is %s: run again %s --secret, nothing was changed", ch.key, secretWord(before.entry.Secret), withOrWithout(before.entry.Secret)))
		case !c.force && len(before.apps)+before.hidden > 0:
			return fail(newValidationError("%q is still inherited by %d app(s) (%s): pass --force to remove it anyway, nothing was changed",
				ch.key, len(before.apps)+before.hidden, appNames(before.apps)))
		}
	}
	if err := ch.refusePlainOverSecret(before); err != nil {
		return fail(err)
	}
	ch.printPlan(before)
	if err := confirmAction(os.Stdin, c.stderr, "Save this and restart the apps one at a time", o.yes, "--yes"); err != nil {
		return fail(err)
	}
	// The prompt may have waited a long time: what was shown must still be true.
	fresh, err := ch.state()
	if err != nil {
		return fail(err)
	}
	if !fresh.same(before) {
		return fail(newValidationError("%q or the apps using it changed after the plan was shown, nothing was changed: run the command again", ch.key))
	}

	if code := ch.write(c); code != exitOK {
		return code
	}
	apps, hidden := before.apps, before.hidden
	if !before.exists {
		if apps, hidden, err = ch.usage(); err != nil {
			return fail(fmt.Errorf("the change was saved, but no app was restarted: %w", err))
		}
	}

	timeout := o.timeout
	if timeout <= 0 {
		timeout = envDurationOr(lookupEnv, envRestartWaitTimeout, 10*time.Minute)
	}
	res := sharedApplyResult{Key: ch.key, Saved: true, HiddenApps: hidden}
	var code int
	res.Apps, code = restartInheritingApps(c.ctx, c.client, apps, timeout, c.stderr)

	render := func() { ch.printApplyResult(res) }
	if err := renderResult(c.stdout, ch.of.Format, ch.of.Query, res, render); err != nil {
		_, _ = fmt.Fprintln(c.stderr, err)
		return exitCodeForError(err)
	}
	return code
}

func secretWord(secret bool) string {
	if secret {
		return "a secret var"
	}
	return "a plain var"
}

func withOrWithout(secret bool) string {
	if secret {
		return "with"
	}
	return "without"
}

// protectedByEnvironment maps every listed environment id to whether it is protected.
func protectedByEnvironment(ctx context.Context, client *Client) (map[string]bool, error) {
	envs, err := client.ListAllEnvironments(ctx)
	if err != nil {
		return nil, fmt.Errorf("list environments: %w", err)
	}
	out := make(map[string]bool, len(envs))
	for _, e := range envs {
		out[e.ID] = e.Protected
	}
	return out, nil
}

// restartInheritingApps stops at the first app that does not come back healthy.
// A skipped or refused app keeps running as it was, so the run goes on.
func restartInheritingApps(ctx context.Context, client *Client, apps []string, timeout time.Duration, progress io.Writer) ([]sharedAppResult, int) {
	out := make([]sharedAppResult, 0, len(apps))
	code := exitOK
	var envs map[string]bool
	if len(apps) > 0 {
		var err error
		if envs, err = protectedByEnvironment(ctx, client); err != nil {
			for _, a := range apps {
				out = append(out, sharedAppResult{App: a, Status: sharedAppNotRestarted, Detail: "could not check which apps are protected: " + err.Error()})
			}
			return out, exitCodeForError(err)
		}
	}
	for i, name := range apps {
		r, appCode := restartOneInheritingApp(ctx, client, name, envs, timeout, progress)
		out = append(out, r)
		if appCode != exitOK {
			code = appCode
		}
		if r.Status == sharedAppFailed {
			for _, rest := range apps[i+1:] {
				out = append(out, sharedAppResult{App: rest, Status: sharedAppNotRestarted, Detail: "stopped after " + name + " failed"})
			}
			break
		}
	}
	return out, code
}

func restartOneInheritingApp(ctx context.Context, client *Client, name string, envs map[string]bool, timeout time.Duration, progress io.Writer) (sharedAppResult, int) {
	result := func(status, detail string) sharedAppResult {
		return sharedAppResult{App: name, Status: status, Detail: detail}
	}
	failed := func(detail string, code int) (sharedAppResult, int) { return result(sharedAppFailed, detail), code }
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return failed("could not read the app: "+err.Error(), exitCodeForError(err))
	}
	// An environment the caller cannot see is treated as protected.
	if protected, listed := envs[app.EnvironmentID]; app.EnvironmentID != "" && (protected || !listed) {
		return result(sharedAppProtected, "its environment is protected or cannot be read"), exitOK
	}
	if app.Suspended {
		return result(sharedAppStopped, "stopped: the change applies when it next starts"), exitOK
	}
	protection, err := client.GetAppProtection(ctx, name)
	if err != nil {
		return failed("could not check app protection: "+err.Error(), exitCodeForError(err))
	}
	if protection.Protected {
		return result(sharedAppProtected, "app is protected"), exitOK
	}
	_, _ = fmt.Fprintf(progress, "restarting %s, waiting up to %s for it to be healthy\n", name, timeout)
	started, err := restartForLeak(ctx, client, name)
	if err != nil {
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusConflict || apiErr.StatusCode == http.StatusLocked) {
			return result(sharedAppRefused, err.Error()), exitAPIError
		}
		return failed("restart not confirmed: "+err.Error(), exitCodeForError(err))
	}
	waited, err := client.WaitForDeploy(ctx, name, started.ID, apiclient.WaitOptions{Window: timeout, Interval: waitPollInterval})
	switch {
	case err != nil:
		return failed("could not follow the restart: "+err.Error(), exitCodeForError(err))
	case !waited.Done:
		return failed("not healthy within "+timeout.String(), exitDeployTimeout)
	case waited.Deploy.Outcome != apiclient.DeployOutcomeHealthy:
		return failed("the restart ended as "+waited.Deploy.Outcome, exitDeployNotHealthy)
	}
	return result(sharedAppRestarted, "healthy"), exitOK
}

func (ch sharedEnvChange) printApplyResult(res sharedApplyResult) {
	w := ch.c.stdout
	if len(res.Apps) == 0 && res.HiddenApps == 0 {
		_, _ = fmt.Fprintln(w, "no apps inherit it, nothing to restart")
	}
	var left []string
	for _, a := range res.Apps {
		_, _ = fmt.Fprintf(w, "%s: %s (%s)\n", a.App, strings.ReplaceAll(a.Status, "_", " "), a.Detail)
		if a.Status == sharedAppFailed || a.Status == sharedAppNotRestarted || a.Status == sharedAppRefused {
			left = append(left, a.App)
		}
	}
	if res.HiddenApps > 0 {
		_, _ = fmt.Fprintf(w, "%d more app(s) not restarted: you cannot read them\n", res.HiddenApps)
	}
	if len(left) > 0 {
		_, _ = fmt.Fprintln(w, "the change is saved. After fixing the cause, restart the rest with:")
		for _, a := range left {
			_, _ = fmt.Fprintf(w, "  %s apps restart %s --wait\n", ch.prog, a)
		}
	}
}

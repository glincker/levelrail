package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	leakKindShape     = "shape"
	secretPreviousTag = "_PREVIOUS"
	restartSource     = "restart"
)

// leakReplaceOpts holds the --replace flags. The new value itself is never a flag.
type leakReplaceOpts struct {
	finding   string
	valueFile string
	generate  bool
	yes       bool
	timeout   time.Duration
}

func (o leakReplaceOpts) validate(dryRun bool) error {
	// ref: c35c0499c7a2
	switch {
	case o.valueFile != "" && o.generate:
		return newValidationError("use either --value-file or --generate, not both")
	case o.valueFile == "" && !o.generate && !dryRun:
		return newValidationError("--replace needs the new value: --value-file PATH, --value-file - for stdin, or --generate for a random one (only for a secret your own app defines, never for a key another company issued)")
	case o.timeout <= 0:
		return newValidationError("--timeout must be a positive duration")
	}
	return nil
}

// leakSources knows which of an app's variables come from its own secret store and which from elsewhere.
type leakSources struct {
	client *Client
	prog   string
	app    apiclient.AppResource
	own    map[string]apiclient.SecretKeyResource
	bound  map[string]apiclient.BoundEnvEntry
	shared []sharedLeakScope
	loaded bool
}

type sharedLeakScope struct {
	scope, id string
	keys      []string
}

func loadLeakSources(ctx context.Context, client *Client, prog, name string) (*leakSources, error) {
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("read app %q: %w", name, err)
	}
	app.Name = name
	keys, err := client.ListSecrets(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("list secrets of app %q: %w", name, err)
	}
	bound, err := client.ListBoundEnv(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("list linked variables of app %q: %w", name, err)
	}
	s := &leakSources{client: client, prog: prog, app: app, own: map[string]apiclient.SecretKeyResource{}, bound: map[string]apiclient.BoundEnvEntry{}}
	for _, k := range keys {
		s.own[k.Key] = k
	}
	for _, b := range bound {
		s.bound[b.Key] = b
	}
	return s, nil
}

// elsewhere says where a value that is not the app's own secret comes from and what to run instead.
// Vault references and links win over the app's own secret at container start, so they are checked first.
func (s *leakSources) elsewhere(ctx context.Context, key string) (why, next string) {
	restart := fmt.Sprintf("%s apps restart %s --wait", s.prog, s.app.Name)
	if _, ok := s.app.VaultEnv[key]; ok {
		return "its value is read from an external secret store", "change it in that store, then " + restart
	}
	if b, ok := s.bound[key]; ok {
		if b.Source == "database" {
			return fmt.Sprintf("it is the credential of database %q", b.SourceName), fmt.Sprintf("%s databases rotate-password %s", s.prog, b.SourceName)
		}
		return fmt.Sprintf("it comes from the linked %s %q", b.Source, b.SourceName), "replace the credential there, then " + restart
	}
	if _, ok := s.own[key]; ok && slices.Contains(s.app.SecretEnv, key) {
		return "", ""
	}
	s.loadShared(ctx)
	for _, sc := range s.shared {
		if slices.Contains(sc.keys, key) {
			return fmt.Sprintf("it is a shared secret of the %s, used by other apps too", sc.scope),
				fmt.Sprintf("%s shared-env rotate --scope %s --id %s %s --value-file PATH", s.prog, sc.scope, sc.id, key)
		}
	}
	return "it is not one of the app's own secrets (it may come from an integration or a shared scope you cannot read)",
		"replace it where it is defined, then " + restart
}

// loadShared reads the scopes in the order they win. A scope the caller may not read is skipped.
func (s *leakSources) loadShared(ctx context.Context) {
	if s.loaded {
		return
	}
	s.loaded = true
	add := func(scope, id string) {
		if id == "" {
			return
		}
		if keys, err := s.client.ListSharedEnvSecretKeys(ctx, scope, id); err == nil {
			s.shared = append(s.shared, sharedLeakScope{scope, id, keys})
		}
	}
	add("environment", s.app.EnvironmentID)
	add("project", s.app.ProjectID)
	if s.app.ProjectID != "" {
		if p, err := s.client.GetProject(ctx, s.app.ProjectID); err == nil {
			add("organization", p.OrgID)
		}
	}
}

func leakDismissCommand(prog, app, id string) string {
	return fmt.Sprintf("%s apps secrets leaks %s --dismiss %s", prog, app, id)
}

// next is the one thing to do about a finding, for the NEXT column.
func (s *leakSources) next(ctx context.Context, l apiclient.SecretLeak) string {
	if l.DismissedAt != nil {
		return "-"
	}
	dismiss := leakDismissCommand(s.prog, s.app.Name, l.ID)
	if l.Kind == leakKindShape {
		return "revoke the key at its issuer, then " + dismiss
	}
	if strings.HasSuffix(l.Name, secretPreviousTag) {
		return fmt.Sprintf("%s apps secrets delete %s %s, then %s", s.prog, s.app.Name, l.Name, dismiss)
	}
	if _, next := s.elsewhere(ctx, l.Name); next != "" {
		return next + ", then " + dismiss
	}
	return fmt.Sprintf("%s apps secrets leaks %s --replace %s --value-file PATH", s.prog, s.app.Name, l.ID)
}

// leakPlan is what the user is shown and what is checked again right before the write.
type leakPlan struct {
	finding apiclient.SecretLeak
	secret  apiclient.SecretKeyResource
}

func buildLeakPlan(ctx context.Context, client *Client, prog, name, id string) (leakPlan, error) {
	leaks, err := client.ListSecretLeaks(ctx, name, true)
	if err != nil {
		return leakPlan{}, fmt.Errorf("list secret findings for app %q: %w", name, err)
	}
	i := slices.IndexFunc(leaks, func(l apiclient.SecretLeak) bool { return l.ID == id })
	if i < 0 {
		return leakPlan{}, newValidationError("app %q has no finding %q, list them with: %s apps secrets leaks %s", name, id, prog, name)
	}
	l := leaks[i]
	if l.DismissedAt != nil {
		return leakPlan{}, newValidationError("finding %s is already dismissed, nothing was changed", id)
	}
	if l.Kind == leakKindShape {
		return leakPlan{}, newValidationError("finding %s is a value shaped like a key (%s), not a stored secret, so there is nothing to replace here: revoke it at its issuer, stop the app from printing it, then run %s", id, l.Name, leakDismissCommand(prog, name, id))
	}
	if strings.HasSuffix(l.Name, secretPreviousTag) {
		return leakPlan{}, newValidationError("%s is the old value kept after a replacement: revoke it at its issuer, then run %s apps secrets delete %s %s and %s", l.Name, prog, name, l.Name, leakDismissCommand(prog, name, id))
	}
	src, err := loadLeakSources(ctx, client, prog, name)
	if err != nil {
		return leakPlan{}, err
	}
	if why, next := src.elsewhere(ctx, l.Name); why != "" {
		return leakPlan{}, newValidationError("%s cannot be replaced on app %q: %s. Nothing was changed. Next: %s, then %s", l.Name, name, why, next, leakDismissCommand(prog, name, id))
	}
	key := src.own[l.Name]
	switch {
	case key.Locked:
		return leakPlan{}, newValidationError("secret %s is locked, nothing was changed: unlock it with %s apps secrets lock %s %s --locked=false", l.Name, prog, name, l.Name)
	case key.BuildTime:
		return leakPlan{}, newValidationError("secret %s is also used while building, so a restart would leave the old value in the image. Nothing was changed. Run %s apps secrets rotation replace %s %s --value-file PATH --yes, redeploy with a new build, then %s", l.Name, prog, name, l.Name, leakDismissCommand(prog, name, id))
	case src.app.Suspended:
		return leakPlan{}, newValidationError("app %q is stopped, so the new value cannot be proven healthy. Nothing was changed. Run %s apps start %s first", name, prog, name)
	case src.app.Target != nil:
		return leakPlan{}, newValidationError("app %q runs on a Kubernetes cluster and cannot be restarted from here. Nothing was changed. Run %s apps secrets rotation replace %s %s --value-file PATH --yes, then redeploy it", name, prog, name, l.Name)
	}
	if p, err := client.GetAppProtection(ctx, name); err == nil && p.Protected {
		return leakPlan{}, newValidationError("app %q is protected, so it cannot be restarted. Nothing was changed. Run %s apps unprotect %s first", name, prog, name)
	}
	return leakPlan{finding: l, secret: key}, nil
}

func printLeakPlan(w io.Writer, name string, p leakPlan, o leakReplaceOpts, policies []apiclient.SecretRotationPolicyResource) {
	source := "read from the file or stdin you gave"
	switch {
	case o.generate:
		source = "a random value generated by the server"
	case o.valueFile == "":
		source = "not given yet (--value-file or --generate)"
	}
	kept := "kept as " + p.finding.Name + secretPreviousTag + " for the server's grace window"
	for _, pol := range policies {
		if pol.Key == p.finding.Name {
			kept = fmt.Sprintf("kept as %s%s for %d hours", pol.Key, secretPreviousTag, pol.GraceHours)
			if pol.GraceHours == 0 {
				kept = "not kept"
			}
		}
	}
	_, _ = fmt.Fprintf(w, "Secret %s of app %q was printed in its logs %d time(s), last at %s.\n\n", p.finding.Name, name, p.finding.Count, p.finding.LastSeen.Format(time.RFC3339))
	_, _ = fmt.Fprintf(w, "  current value:  hidden, stored %s\n  new value:      %s\n  old value:      %s\n  then:           restart %q, wait until it is healthy, dismiss finding %s\n\n", p.secret.UpdatedAt, source, kept, name, p.finding.ID)
	_, _ = fmt.Fprintln(w, "Levelrail cannot revoke the old key. If another company issued it, revoke it there.")
}

// readLeakValue returns the new value, or "" to have the server generate one.
func readLeakValue(o leakReplaceOpts, stderr io.Writer) (string, error) {
	if o.generate {
		return "", nil
	}
	return readNewSecretValue(o.valueFile, stderr)
}

// readNewSecretValue reads --value-file and never returns an empty value. Its errors never repeat the
// argument: someone may have typed the secret there by mistake.
func readNewSecretValue(path string, stderr io.Writer) (string, error) {
	var raw string
	var err error
	if path == "-" && stdinIsTerminal() {
		raw, err = promptHidden(stderr, "New value (input hidden): ")
	} else {
		raw, err = readSecretFileOrStdin(path)
	}
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return "", newValidationError("could not read the new value given with --value-file: %v", err)
	}
	v := strings.TrimRight(raw, "\r\n")
	if v == "" {
		return "", newValidationError("the new value is empty, nothing was changed")
	}
	return v, nil
}

// leakReplaceResult never holds a value.
type leakReplaceResult struct {
	App               string `json:"app"`
	Finding           string `json:"finding_id"`
	Key               string `json:"key"`
	Status            string `json:"status"`
	Replaced          bool   `json:"replaced"`
	Dismissed         bool   `json:"dismissed"`
	DeployID          string `json:"deploy_id,omitempty"`
	PreviousExpiresAt string `json:"previous_expires_at,omitempty"`
	Message           string `json:"message"`
	Next              string `json:"next,omitempty"`
}

func runLeakReplace(client *Client, prog, name string, o leakReplaceOpts, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	ctx := context.Background()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	if err := o.validate(dryRunRequested); err != nil {
		return fail(err)
	}
	plan, err := buildLeakPlan(ctx, client, prog, name, o.finding)
	if err != nil {
		return fail(err)
	}
	policies, _ := client.ListSecretRotation(ctx, name) // only refines the grace text
	printLeakPlan(stderr, name, plan, o, policies)
	res := leakReplaceResult{App: name, Finding: o.finding, Key: plan.finding.Name}
	finish := func(code int) int {
		if err := renderResult(stdout, of.Format, of.Query, res, func() {
			_, _ = fmt.Fprintln(stdout, res.Message)
			if res.Next != "" {
				_, _ = fmt.Fprintf(stdout, "Next: %s\n", res.Next)
			}
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return code
	}
	if dryRunRequested {
		res.Status, res.Message = "dry_run", "Dry run: nothing was changed."
		return finish(exitOK)
	}
	value, err := readLeakValue(o, stderr)
	if err != nil {
		return fail(err)
	}
	if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("Replace %s and restart %q", plan.finding.Name, name), o.yes, "--yes"); err != nil {
		return fail(err)
	}
	// The prompt may have waited a long time: what was shown must still be true.
	fresh, err := buildLeakPlan(ctx, client, prog, name, o.finding)
	if err != nil {
		return fail(err)
	}
	if fresh.secret.UpdatedAt != plan.secret.UpdatedAt || fresh.finding.Name != plan.finding.Name {
		return fail(newValidationError("secret %s changed after the plan was shown, nothing was changed by this command: run it again to see the current state", plan.finding.Name))
	}

	dismiss := leakDismissCommand(prog, name, o.finding)
	retry := fmt.Sprintf("%s apps restart %s --wait && %s", prog, name, dismiss)
	policy, err := client.RotateSecretValue(ctx, name, plan.finding.Name, value)
	if err != nil {
		var apiErr *apiclient.APIError
		answered := errors.As(err, &apiErr)
		switch {
		case answered && apiErr.Code == "secret_same_value":
			res.Status = "same_value"
			res.Message = fmt.Sprintf("The value you gave for %s is already the stored one, so nothing was changed and finding %s stays open. If it is the leaked value, run this again with a different one.", res.Key, res.Finding)
			res.Next = "if an earlier run stored this new value, finish it with " + retry
			return finish(exitAPIError)
		case !answered || apiErr.StatusCode >= http.StatusInternalServerError:
			res.Status = "unknown"
			res.Message = fmt.Sprintf("The server did not confirm the replacement of %s (%v), so the new value may or may not be stored. Finding %s stays open.", res.Key, err, res.Finding)
			res.Next = fmt.Sprintf("check when %s was last stored with %s apps secrets list %s. If it is newer than %s, finish with %s. If not, run this command again", res.Key, prog, name, plan.secret.UpdatedAt, retry)
			return finish(exitCodeForError(err))
		}
		return fail(fmt.Errorf("replace secret %s of app %q, finding %s stays open: %w", plan.finding.Name, name, o.finding, err))
	}
	res.Replaced, res.PreviousExpiresAt = true, policy.PreviousExpiresAt
	stillOpen := func(status, message string, code int) int {
		res.Status = status
		res.Message = fmt.Sprintf("%s The new value of %s is stored and finding %s stays open. Do not replace it again.", message, res.Key, res.Finding)
		return finish(code)
	}

	started, err := restartForLeak(ctx, client, name)
	if err != nil {
		res.Next = retry
		return stillOpen("not_restarted", fmt.Sprintf("The restart of %q was not confirmed: %v.", name, err), exitCodeForError(err))
	}
	res.DeployID = started.ID
	if !jsonOut {
		_, _ = fmt.Fprintf(stderr, "value stored, waiting up to %s for the restart to be healthy\n", o.timeout)
	}
	waited, err := client.WaitForDeploy(ctx, name, started.ID, apiclient.WaitOptions{Window: o.timeout, Interval: waitPollInterval})
	switch {
	case err != nil:
		res.Next = retry
		return stillOpen("unknown", fmt.Sprintf("The restart of %q could not be followed: %v.", name, err), exitCodeForError(err))
	case !waited.Done:
		res.Next = fmt.Sprintf("%s apps deploys wait %s %s && %s", prog, name, started.ID, dismiss)
		return stillOpen("timeout", fmt.Sprintf("The restart of %q was not healthy within %s.", name, o.timeout), exitDeployTimeout)
	case waited.Deploy.Outcome != apiclient.DeployOutcomeHealthy:
		res.Next = "fix the cause, then " + retry
		return stillOpen("restart_failed", fmt.Sprintf("The restart of %q ended as %s, so the old container may still serve with the old value.", name, waited.Deploy.Outcome), exitDeployNotHealthy)
	}

	// The server checks its logs up to now, so a new value that leaked during the restart keeps the finding open.
	if err := client.ResolveSecretLeak(ctx, name, o.finding, started.StartedAt); err != nil {
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) && apiErr.Code == "secret_seen_again" {
			res.Next = "stop the app from printing " + res.Key + ", then check with " + prog + " apps secrets leaks " + name
			return stillOpen("still_printed", fmt.Sprintf("App %q is healthy, but it printed %s again after the restart began, so the new value may be in the logs too.", name, res.Key), exitCheckFailed)
		}
		res.Next = "check the app's logs for the secret, then " + dismiss
		return stillOpen("not_dismissed", fmt.Sprintf("App %q is healthy, but the finding could not be closed: %v.", name, err), exitCodeForError(err))
	}
	res.Status, res.Dismissed = "closed", true
	res.Message = fmt.Sprintf("%s replaced, %q restarted and healthy, finding %s closed.", res.Key, name, res.Finding)
	if res.PreviousExpiresAt != "" {
		res.Message += fmt.Sprintf(" The app can still read the old value as %s%s until %s.", res.Key, secretPreviousTag, res.PreviousExpiresAt)
	}
	res.Next = "revoke the old key at its issuer if another company issued it, and stop the app from printing the secret"
	return finish(exitOK)
}

// restartForLeak restarts the app and returns the deploy record of that restart, never an older one.
func restartForLeak(ctx context.Context, client *Client, name string) (apiclient.DeployAttemptResource, error) {
	var none apiclient.DeployAttemptResource
	before, _, err := client.ListDeployAttemptsPage(ctx, name, apiclient.DeployAttemptFilter{Limit: deployPollPage})
	if err != nil {
		return none, fmt.Errorf("read its deploys: %w", err)
	}
	known := make(map[string]bool, len(before))
	for _, a := range before {
		known[a.ID] = true
	}
	if _, err := client.RestartApp(ctx, name); err != nil {
		return none, err
	}
	after, _, err := client.ListDeployAttemptsPage(ctx, name, apiclient.DeployAttemptFilter{Limit: deployPollPage})
	if err != nil {
		return none, fmt.Errorf("read the restart's deploy record: %w", err)
	}
	for _, a := range after {
		if !known[a.ID] && a.Source == restartSource {
			return a, nil
		}
	}
	return none, errors.New("the server recorded no deploy for the restart")
}

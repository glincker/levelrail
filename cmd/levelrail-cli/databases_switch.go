package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/spec"
)

// databaseSwitchCallTimeout bounds the calls that change one app, so a stuck server cannot hang the command.
const databaseSwitchCallTimeout = 2 * time.Minute

type databaseSwitchEnd struct {
	Name string `json:"name"`
	// InstanceID tells this database from a later one with the same name.
	InstanceID string `json:"instance_id"`
	Engine     string `json:"engine"`
	Version    string `json:"version"`
	NodeID     string `json:"node_id,omitempty"`
}

type databaseSwitchLink struct {
	EnvVar string `json:"env_var"`
	Field  string `json:"field"`
	Kind   string `json:"kind"`
}

// databaseSwitchApp is one app in the plan. State is only set once the switch ran.
type databaseSwitchApp struct {
	App     string               `json:"app"`
	Links   []databaseSwitchLink `json:"links"`
	Blocked string               `json:"blocked,omitempty"`
	State   string               `json:"state,omitempty"`
	Error   string               `json:"error,omitempty"`
}

const (
	switchStateMoved      = "moved"
	switchStateUnverified = "moved, not verified"
	switchStateFailed     = "failed"
	switchStateNotStarted = "not started"
	switchStateBlocked    = "blocked"
)

type databaseSwitchPlan struct {
	From     databaseSwitchEnd   `json:"from"`
	To       databaseSwitchEnd   `json:"to"`
	Apps     []databaseSwitchApp `json:"apps"`
	Warnings []string            `json:"warnings"`
	// PlanID covers both databases, every link's current value and the warnings.
	PlanID string `json:"plan_id"`
	// GoBack is the command that moves back exactly the links that were moved.
	GoBack string `json:"go_back,omitempty"`
}

func (p databaseSwitchPlan) movable() int {
	// ref: c53752a24799
	n := 0
	for _, a := range p.Apps {
		if a.Blocked == "" {
			n++
		}
	}
	return n
}

func runDatabasesSwitch(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases switch", "print the plan or the result as JSON to stdout and nothing else", stderr)
	var apps repeatedFlag
	var dryRun bool
	var confirm, planID, timeout string
	fs.Var(&apps, "app", "app to move, or APP:VAR for one variable of it (repeatable, default: every linked app)")
	fs.BoolVar(&dryRun, "dry-run", false, "print the plan and its id, change nothing")
	fs.StringVar(&confirm, "confirm", "", "must equal <to>, instead of typing it; needs --plan")
	fs.StringVar(&planID, "plan", "", "plan id printed by --dry-run; refused when anything in the plan changed since")
	fs.StringVar(&timeout, "timeout", "5m", "how long to wait for each app to run before it is put back")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesSwitchUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, "databases switch", "<from> <to>", 2)
	if !ok {
		return exitUsage
	}
	from, to := pos[0], pos[1]
	limit, err := parseOpTimeout(timeout)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	plan, err := planDatabaseSwitch(ctx, client, from, to, apps)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if dryRun || len(plan.Apps) == 0 {
		return writeScheduledTaskResult(stdout, stderr, of, plan, func() {
			printDatabaseSwitchPlan(stdout, plan)
			if plan.movable() > 0 {
				_, _ = fmt.Fprintf(stdout, "plan id: %s\nnothing was changed\n", plan.PlanID)
			}
		})
	}
	printDatabaseSwitchPlan(stderr, plan)
	if plan.movable() == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("no app can be moved to %q: see the reasons above", to))
	}
	if err := confirmDatabaseSwitch(plan, confirm, planID, os.Stdin, stderr); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	// The prompt can stay open for long, so what was confirmed is read again.
	now, err := planDatabaseSwitch(ctx, client, from, to, apps)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if now.PlanID != plan.PlanID {
		return reportError(stdout, stderr, jsonOut, newValidationError("the databases or their links changed since the plan was shown, so nothing was moved: run the command again"))
	}

	// From here on Ctrl-C must not leave an app halfway between the databases.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	code := runDatabaseSwitch(ctx, client, prog, goBackFlags(apiURLFlag, profileFlag), &plan, limit, stderr)
	if printed := writeScheduledTaskResult(stdout, stderr, of, plan, func() { printDatabaseSwitchResult(stdout, plan) }); printed != exitOK {
		return printed
	}
	return code
}

func databasesSwitchUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases switch <from> <to> [--app NAME[:VAR]]... [flags]

Moves apps from one database to another of the same engine, such as a backup
restored as a new database. Each app keeps its variable names, is restarted and
must come up before the next one starts. An app that does not come up is put
back on <from> and the rest are not touched. <from> is never changed or deleted.

The plan is shown first and you type the name of <to> to go on. In a script run
it with --dry-run, then again with --confirm <to> --plan ID.

Flags:
  --app string       app to move, or APP:VAR for one variable of it (repeatable, default: every linked app)
  --dry-run          print the plan and its id, change nothing
  --confirm string   must equal <to>, instead of typing it; needs --plan
  --plan string      plan id printed by --dry-run; refused when anything in the plan changed since
  --timeout string   how long to wait for each app to run before it is put back (default 5m)
  --token string     API token (default: %[2]s env var, then the credentials file)
  --api-url string   control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string   named credentials profile to read (overrides APP_PROFILE, default "default")
  --json             print the plan or the result as JSON to stdout, nothing else
  --output string    output format: json, ndjson, yaml, table, wide, text or name
  --query string     JMESPath expression to filter the result before printing
  -h, --help         show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func confirmDatabaseSwitch(plan databaseSwitchPlan, confirm, planID string, stdin *os.File, stderr io.Writer) error {
	if planID != "" && planID != plan.PlanID {
		return newValidationError("--plan %q is not the current plan, the databases or their links changed: look at it again with --dry-run", planID)
	}
	if confirm != "" && planID == "" {
		return newValidationError("--confirm needs --plan with the id that --dry-run prints")
	}
	if confirm == "" && (ciMode || !isTerminal(stdin)) {
		return newValidationError("moving apps needs confirmation but input is disabled: run with --dry-run, then pass --confirm %s --plan ID", plan.To.Name)
	}
	return confirmDatabaseName(plan.To.Name, confirm, fmt.Sprintf("this restarts %d app(s) on database %q", plan.movable(), plan.To.Name), stdin, stderr)
}

func planDatabaseSwitch(ctx context.Context, client *Client, from, to string, only []string) (databaseSwitchPlan, error) {
	plan := databaseSwitchPlan{Apps: []databaseSwitchApp{}, Warnings: []string{}}
	if from == to {
		return plan, newValidationError("<from> and <to> are the same database")
	}
	src, err := client.GetDatabase(ctx, from)
	if err != nil {
		return plan, fmt.Errorf("get database %q: %w", from, err)
	}
	dst, err := client.GetDatabase(ctx, to)
	if err != nil {
		return plan, fmt.Errorf("get database %q: %w", to, err)
	}
	if src.Engine != dst.Engine {
		return plan, newValidationError("%q is %s and %q is %s: apps can only move to the same engine", from, src.Engine, to, dst.Engine)
	}
	if src.InstanceID == "" || dst.InstanceID == "" {
		return plan, newValidationError("this server cannot move database links yet: upgrade it first")
	}
	if err := checkSwitchTarget(ctx, client, dst); err != nil {
		return plan, err
	}
	plan.From = databaseSwitchEnd{src.Name, src.InstanceID, src.Engine, src.Version, src.NodeID}
	plan.To = databaseSwitchEnd{dst.Name, dst.InstanceID, dst.Engine, dst.Version, dst.NodeID}
	related, err := restoreRelation(ctx, client, from, to)
	if err != nil {
		return plan, err
	}
	if !related {
		plan.Warnings = append(plan.Warnings, fmt.Sprintf("no finished restore between %q and %q was found: check that %q has the data these apps need", from, to, to))
	}
	if src.Version != dst.Version {
		plan.Warnings = append(plan.Warnings, fmt.Sprintf("the versions differ: %s %s and %s", src.Engine, src.Version, dst.Version))
	}
	if src.BackupSchedule != "" && dst.BackupSchedule == "" {
		plan.Warnings = append(plan.Warnings, fmt.Sprintf("%q has a backup schedule and %q has none", from, to))
	}

	links, err := client.ListDatabaseLinks(ctx, from)
	if err != nil {
		return plan, fmt.Errorf("list links for database %q: %w", from, err)
	}
	links, err = selectSwitchLinks(links, only, from)
	if err != nil {
		return plan, err
	}
	for _, l := range links {
		if l.Kind == "" {
			return plan, newValidationError("this server cannot move database links yet: upgrade it first")
		}
		link := databaseSwitchLink{EnvVar: l.EnvVar, Field: l.Field, Kind: l.Kind}
		// The list is sorted by app.
		if n := len(plan.Apps); n == 0 || plan.Apps[n-1].App != l.App {
			plan.Apps = append(plan.Apps, databaseSwitchApp{App: l.App})
		}
		a := &plan.Apps[len(plan.Apps)-1]
		// The server replaces both records when an app stores the same variable twice.
		if !slices.ContainsFunc(a.Links, func(o databaseSwitchLink) bool { return o.EnvVar == link.EnvVar && o.Field == link.Field }) {
			a.Links = append(a.Links, link)
		}
	}
	for i := range plan.Apps {
		if plan.Apps[i].Blocked, err = databaseSwitchBlocked(ctx, client, plan.Apps[i].App); err != nil {
			return plan, err
		}
		if plan.Apps[i].Blocked != "" && len(only) > 0 {
			return plan, newValidationError("app %q cannot be moved: %s", plan.Apps[i].App, plan.Apps[i].Blocked)
		}
	}
	body, err := json.Marshal([]any{plan.From, plan.To, plan.Apps, plan.Warnings})
	if err != nil {
		return plan, fmt.Errorf("build plan id: %w", err)
	}
	sum := sha256.Sum256(body)
	plan.PlanID = hex.EncodeToString(sum[:8])
	return plan, nil
}

// checkSwitchTarget refuses a database that cannot serve apps right now.
func checkSwitchTarget(ctx context.Context, client *Client, db apiclient.DatabaseResource) error {
	switch {
	case db.ProvisionState != "":
		return newValidationError("database %q is not ready (%s): wait until it runs", db.Name, db.ProvisionState)
	case db.Suspended || db.Sleeping:
		return newValidationError("database %q is stopped: start it first", db.Name)
	}
	conditions, err := client.GetDatabaseStatus(ctx, db.Name)
	if err != nil {
		return fmt.Errorf("get status of database %q: %w", db.Name, err)
	}
	if !slices.ContainsFunc(conditions, func(c apiclient.ConditionResource) bool { return c.Type == "Ready" && c.Status == "True" }) {
		return newValidationError("database %q is not ready yet: wait until it runs", db.Name)
	}
	return nil
}

// restoreRelation reports whether one database was restored from the other. A
// restore into to that did not succeed is an error, its data is not complete.
func restoreRelation(ctx context.Context, client *Client, from, to string) (bool, error) {
	for _, pair := range [][2]string{{from, to}, {to, from}} {
		rows, err := client.ListCloneRestores(ctx, pair[0])
		if err != nil {
			return false, fmt.Errorf("list restores of database %q: %w", pair[0], err)
		}
		// Newest first, so the first match is the current state.
		i := slices.IndexFunc(rows, func(r apiclient.CloneRestoreResource) bool { return r.NewDatabaseName == pair[1] })
		if i < 0 {
			continue
		}
		if rows[i].Status == "succeeded" {
			return true, nil
		}
		if pair[1] == to {
			return false, newValidationError("the restore into %q is %s, so no app was moved: wait for it to succeed or restore again", to, rows[i].Status)
		}
	}
	return false, nil
}

// selectSwitchLinks keeps the links named by --app, and fails on a name that matches none.
func selectSwitchLinks(links []apiclient.DatabaseLink, only []string, from string) ([]apiclient.DatabaseLink, error) {
	if len(only) == 0 {
		return links, nil
	}
	keep := make([]bool, len(links))
	for _, want := range only {
		app, envVar, oneVar := strings.Cut(want, ":")
		found := false
		for i, l := range links {
			if l.App == app && (!oneVar || l.EnvVar == envVar) {
				keep[i], found = true, true
			}
		}
		if !found {
			return nil, newValidationError("--app %q is not linked to database %q", want, from)
		}
	}
	out := make([]apiclient.DatabaseLink, 0, len(links))
	for i, l := range links {
		if keep[i] {
			out = append(out, l)
		}
	}
	return out, nil
}

// databaseSwitchBlocked says why app must be changed by hand, or "".
func databaseSwitchBlocked(ctx context.Context, client *Client, name string) (string, error) {
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return "", fmt.Errorf("get app %q: %w", name, err)
	}
	switch {
	case app.ManagedByStack != "":
		return fmt.Sprintf("it is managed by stack %q, change the database in its stack file", app.ManagedByStack), nil
	case app.Health != nil && spec.IsRunToCompletionRestart(app.Health.Restart):
		return "it runs to completion, so a restart would run its job again", nil
	case app.Suspended:
		return "it is stopped, start it first", nil
	}
	stack, err := composeStackOf(ctx, client, name)
	if err != nil {
		return "", err
	}
	if stack != "" {
		return fmt.Sprintf("it is a service of compose stack %q, change the database in its compose file", stack), nil
	}
	pending, err := client.GetPendingChanges(ctx, name)
	if err != nil {
		return "", fmt.Errorf("check app %q for other saved changes: %w", name, err)
	}
	if pending.Pending {
		return fmt.Sprintf("it has saved changes that a restart would apply too (%s), apply them first", describePendingChanges(pending)), nil
	}
	return "", nil
}

func printDatabaseSwitchPlan(w io.Writer, plan databaseSwitchPlan) {
	if len(plan.Apps) == 0 {
		_, _ = fmt.Fprintf(w, "no apps that you can see are linked to %q\n", plan.From.Name)
		return
	}
	_, _ = fmt.Fprintf(w, "move apps from %s %s %q to %q:\n", plan.From.Engine, plan.From.Version, plan.From.Name, plan.To.Name)
	for _, a := range plan.Apps {
		if a.Blocked != "" {
			_, _ = fmt.Fprintf(w, "  %s: not moved, %s\n", a.App, a.Blocked)
			continue
		}
		for _, l := range a.Links {
			_, _ = fmt.Fprintf(w, "  %s: %s (%s) %s -> %s\n", a.App, l.EnvVar, l.Field, plan.From.Name, plan.To.Name)
		}
	}
	_, _ = fmt.Fprintf(w, `  each app restarts, one at a time; until the last one is moved, apps write to both databases
  data written to %q since the restore is not in %q
  %q is kept, not deleted; apps you cannot see are not listed
  a later deploy of an app.yaml that names %q moves that app back: change it there too
`, plan.From.Name, plan.To.Name, plan.From.Name, plan.From.Name)
	for _, warning := range plan.Warnings {
		_, _ = fmt.Fprintf(w, "  warning: %s\n", warning)
	}
}

func printDatabaseSwitchResult(w io.Writer, plan databaseSwitchPlan) {
	for _, a := range plan.Apps {
		_, _ = fmt.Fprintf(w, "%s: %s\n", a.App, a.State)
		switch {
		case a.Error != "":
			_, _ = fmt.Fprintf(w, "  %s\n", a.Error)
		case a.Blocked != "":
			_, _ = fmt.Fprintf(w, "  %s\n", a.Blocked)
		case a.State == switchStateUnverified:
			_, _ = fmt.Fprintln(w, "  the server could not show its containers, so check by hand that it works")
		}
	}
	if plan.GoBack != "" {
		_, _ = fmt.Fprintf(w, "%q is kept. To go back (what was written to %q since stays there):\n  %s\n", plan.From.Name, plan.To.Name, plan.GoBack)
	}
}

// goBackFlags repeats the flags that chose the server, so the printed command
// cannot reach another one. It never carries a credential.
func goBackFlags(apiURL, profile string) []string {
	var out []string
	if u, err := url.Parse(apiURL); apiURL != "" && err == nil {
		u.User = nil
		out = append(out, "--api-url", u.String())
	}
	if profile != "" {
		out = append(out, "--profile", profile)
	}
	return out
}

// runDatabaseSwitch moves the apps in order and stops at the first that fails.
func runDatabaseSwitch(ctx context.Context, client *Client, prog string, serverFlags []string, plan *databaseSwitchPlan, timeout time.Duration, stderr io.Writer) int {
	code := exitOK
	goBack := []string{prog, "databases", "switch", plan.To.Name, plan.From.Name}
	moved := false
	for i := range plan.Apps {
		a := &plan.Apps[i]
		switch {
		case a.Blocked != "":
			a.State = switchStateBlocked
			continue
		case code != exitOK || ctx.Err() != nil:
			a.State = switchStateNotStarted
			code = interruptedOr(ctx, code)
			continue
		}
		_, _ = fmt.Fprintf(stderr, "moving app %q; Ctrl-C puts it back first, so let it finish\n", a.App)
		verified, err := switchAppDatabase(ctx, client, *plan, *a, timeout)
		if err != nil {
			a.State, a.Error = switchStateFailed, err.Error()
			code = interruptedOr(ctx, exitCodeForError(err))
			if rollout := (*switchRolloutError)(nil); errors.As(err, &rollout) {
				code = rollout.code
			}
			continue
		}
		a.State = switchStateMoved
		if !verified {
			a.State = switchStateUnverified
		}
		moved = true
		for _, l := range a.Links {
			goBack = append(goBack, "--app", a.App+":"+l.EnvVar)
		}
	}
	if moved {
		plan.GoBack = quoteArgv(append(goBack, serverFlags...))
	}
	return code
}

// switchAppDatabase moves every planned link of one app, restarts it and waits
// until a new container serves. Any failure puts the links back on plan.From.
func switchAppDatabase(ctx context.Context, client *Client, plan databaseSwitchPlan, a databaseSwitchApp, timeout time.Duration) (verified bool, err error) {
	sctx, cancel := context.WithTimeout(ctx, databaseSwitchCallTimeout)
	defer cancel()
	// Earlier apps may have taken minutes, so look at this one again.
	blocked, err := databaseSwitchBlocked(sctx, client, a.App)
	if err != nil {
		return false, err
	}
	if blocked != "" {
		return false, newValidationError("not changed: %s", blocked)
	}
	// Only this route refuses a protected environment. Nothing is pending, so it changes nothing itself.
	if _, err := client.ApplyPendingChanges(sctx, a.App); err != nil {
		return false, fmt.Errorf("not changed, the app cannot be restarted now: %w", err)
	}
	prior, err := latestDeployID(sctx, client, a.App)
	if err != nil {
		return false, err
	}
	before, err := runningContainerNames(sctx, client, a.App)
	if err != nil {
		return false, err
	}

	undo := func(tried int, cause error, restart bool) error {
		// The failure may be that ctx ended, so putting things back gets its own time.
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), databaseSwitchCallTimeout)
		defer cancel()
		return undoDatabaseSwitch(uctx, client, plan, a, tried, cause, restart)
	}
	for i, l := range a.Links {
		conn, err := client.ReplaceDatabaseLink(sctx, plan.From.Name, plan.To.Name, apiclient.DatabaseLink{App: a.App, EnvVar: l.EnvVar, Field: l.Field})
		if err != nil {
			tried := i + 1
			if refusedByServer(err) {
				tried = i
			}
			return false, undo(tried, fmt.Errorf("move %s: %w", l.EnvVar, err), false)
		}
		if conn.CrossNode && !conn.MeshDNS {
			return false, undo(i+1, newValidationError("the app runs on another server than %q and there is no private network between them", plan.To.Name), false)
		}
	}
	if _, err := client.RestartApp(sctx, a.App); err != nil {
		return false, undo(len(a.Links), fmt.Errorf("restart: %w", err), !refusedByServer(err))
	}
	verified, err = waitDatabaseSwitchRollout(ctx, client, a.App, prior, before, timeout)
	if err != nil {
		return false, undo(len(a.Links), err, true)
	}
	return verified, nil
}

// undoDatabaseSwitch puts the first tried links back on plan.From after cause.
// restart is set when a container may already run with the new ones.
func undoDatabaseSwitch(ctx context.Context, client *Client, plan databaseSwitchPlan, a databaseSwitchApp, tried int, cause error, restart bool) error {
	if tried == 0 {
		return fmt.Errorf("%w (the app was not changed)", cause)
	}
	var failed []error
	for _, l := range a.Links[:tried] {
		link := apiclient.DatabaseLink{App: a.App, EnvVar: l.EnvVar, Field: l.Field}
		_, err := client.ReplaceDatabaseLink(ctx, plan.To.Name, plan.From.Name, link)
		if err != nil && !stillLinked(ctx, client, plan.From.Name, link) {
			failed = append(failed, fmt.Errorf("%s may still point at %q: %w", l.EnvVar, plan.To.Name, err))
		}
	}
	if len(failed) > 0 {
		return errors.Join(append([]error{cause}, failed...)...)
	}
	out := fmt.Errorf("%w (the app was set back to %q)", cause, plan.From.Name)
	if !restart {
		// The write itself marks the app as changed, which would block the next try.
		return fmt.Errorf("%w; it still runs unchanged but shows a pending change, apply it with \"apps apply %s\" before you try again", out, a.App)
	}
	if _, err := client.RestartApp(ctx, a.App); err != nil {
		out = errors.Join(out, fmt.Errorf("it may still run on %q until you restart it: %w", plan.To.Name, err))
	}
	return out
}

// stillLinked covers a move whose answer was lost and that never took effect.
func stillLinked(ctx context.Context, client *Client, database string, link apiclient.DatabaseLink) bool {
	links, err := client.ListDatabaseLinks(ctx, database)
	return err == nil && slices.ContainsFunc(links, func(l apiclient.DatabaseLink) bool {
		return l.App == link.App && l.EnvVar == link.EnvVar && l.Field == link.Field
	})
}

// runningContainerNames is nil when this server cannot list containers.
func runningContainerNames(ctx context.Context, client *Client, app string) (map[string]bool, error) {
	containers, err := client.ListAppContainers(ctx, app)
	if err != nil {
		if refusedByServer(err) || isNotImplemented(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("list containers: %w", err)
	}
	names := map[string]bool{}
	for _, c := range containers {
		if c.State == "running" {
			names[c.Name] = true
		}
	}
	return names, nil
}

// waitDatabaseSwitchRollout waits for this restart's own deploy record, then for a
// container that did not run before: an older pass can report the deploy healthy.
func waitDatabaseSwitchRollout(parent context.Context, client *Client, app, prior string, before map[string]bool, timeout time.Duration) (verified bool, err error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	ended := func() error {
		if parent.Err() != nil {
			return &switchRolloutError{exitInterrupted, "interrupted before the app ran on the new database"}
		}
		return &switchRolloutError{exitDeployTimeout, fmt.Sprintf("the app did not run on the new database within %s", timeout)}
	}
	id, err := latestDeployID(ctx, client, app)
	if err != nil {
		if ctx.Err() != nil {
			return false, ended()
		}
		return false, err
	}
	if id == prior {
		return false, &switchRolloutError{exitDeployFailed, "the server recorded no restart of the app"}
	}
	res, err := client.WaitForDeploy(ctx, app, id, apiclient.WaitOptions{Interval: opWaitPollInterval})
	switch {
	case ctx.Err() != nil:
		return false, ended()
	case err != nil:
		return false, err
	case res.Deploy.Outcome != apiclient.DeployOutcomeHealthy:
		return false, &switchRolloutError{exitDeployFailed, fmt.Sprintf("the app did not start on the new database: %s %s", res.Deploy.Outcome, res.Deploy.OutcomeReason)}
	}
	for {
		if appReady(ctx, client, app) {
			if before == nil {
				return false, nil
			}
			containers, err := client.ListAppContainers(ctx, app)
			if err == nil && slices.ContainsFunc(containers, func(c apiclient.AppContainer) bool {
				healthy := c.Health == nil || slices.Contains([]string{"", "none", "healthy"}, c.Health.Status)
				return c.State == "running" && !before[c.Name] && healthy
			}) {
				return true, nil
			}
		}
		select {
		case <-ctx.Done():
			return false, ended()
		case <-time.After(opWaitPollInterval):
		}
	}
}

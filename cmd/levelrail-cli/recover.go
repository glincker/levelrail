package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/jmespath/go-jmespath"
)

// Results used on top of the ones run-failed defines for scheduled jobs.
const (
	recoverAlreadyFine = "already_fine"
	recoverNeedsPick   = "needs_pick"
)

const (
	recoverBackup       = "backup"
	recoverControlPlane = "control_plane"
	recoverMail         = "mail"
	recoverJob          = "job"
	recoverFunction     = "function"
	recoverWebhook      = "webhook"
	recoverPipeline     = "pipeline"

	recoverHistory      = 100
	recoverFailureRunes = 160
)

var recoverKinds = []string{recoverBackup, recoverControlPlane, recoverMail, recoverJob, recoverFunction, recoverWebhook, recoverPipeline}

type recoverRow struct {
	Kind        string    `json:"kind"`
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	App         string    `json:"app,omitempty"`
	Database    string    `json:"database,omitempty"`
	Command     string    `json:"command,omitempty"`
	FailedAt    time.Time `json:"failed_at"`
	Failure     string    `json:"failure"`
	Failures    int       `json:"failures"`
	SideEffects []string  `json:"side_effects"`
	Result      string    `json:"result"`
	Detail      string    `json:"detail,omitempty"`
	// NewID is what this rerun created: a backup or a job run.
	NewID      string `json:"new_id,omitempty"`
	LogCommand string `json:"log_command,omitempty"`

	item apiclient.RecoveryItem
	task scheduledTaskResource
}

type recoverGroup struct {
	Kind  string       `json:"kind"`
	State string       `json:"state"`
	Note  string       `json:"note,omitempty"`
	More  bool         `json:"more"`
	Items []recoverRow `json:"items"`
}

type recoverResult struct {
	DryRun bool           `json:"dry_run"`
	Since  time.Time      `json:"since"`
	Until  time.Time      `json:"until"`
	Kinds  []recoverGroup `json:"kinds"`
}

type recoverRunner struct {
	jobRFRunner
	query apiclient.RecoveryQuery
}

func runRecover(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 2e5a4dc551d1
	if len(args) > 0 {
		switch args[0] {
		case "interrupted":
			return runRecoverInterrupted(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "recover", "print one JSON document to stdout and nothing else", stderr)
	var sinceFlag, untilFlag string
	var kinds, include repeatedFlag
	var dryRun, yes bool
	r := recoverRunner{jobRFRunner: jobRFRunner{prog: prog, stderr: stderr}}
	fs.StringVar(&sinceFlag, "since", jobRFDefaultSince, "failures since: an age such as 2h or 3d, or an RFC3339 time with its zone")
	fs.StringVar(&untilFlag, "until", "", "failures until, in the same form as --since (default: now)")
	fs.Var(&kinds, "kind", "only these kinds, repeatable or a comma list: backup, control_plane, mail, job, function, webhook, pipeline")
	fs.StringVar(&r.query.App, "app", "", "only this app")
	fs.Var(&include, "include", "also rerun this item id although it needs your pick, repeatable")
	fs.BoolVar(&dryRun, "dry-run", false, "print the plan and start nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.BoolVar(&r.wait, "wait", false, "wait for each rerun and report its result")
	fs.DurationVar(&r.timeout, "wait-timeout", jobRFDefaultWait, "how long to wait for one rerun with --wait")
	fs.DurationVar(&r.poll, "poll", jobRFDefaultPoll, "status poll interval with --wait")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, recoverUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("recover takes no arguments, use --app NAME for one app"))
	}
	if r.wait && (r.timeout <= 0 || r.poll <= 0) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--wait-timeout and --poll must be positive"))
	}
	// A query that cannot be read must not hide the result of work that already started.
	if of.Query != "" && !strings.HasPrefix(of.Query, fieldsQueryPrefix) {
		if _, err := jmespath.Compile(of.Query); err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("--query %q: %s", of.Query, err))
		}
	}
	now := time.Now()
	var err error
	if r.query.Since, err = jobRFSince(sinceFlag, now); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if untilFlag != "" {
		if r.query.Until, err = jobRFSince(untilFlag, now); err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("--until %q: use an age such as 1h, or an RFC3339 time with its zone", untilFlag))
		}
	}
	for _, k := range kinds {
		r.query.Kinds = append(r.query.Kinds, strings.Split(k, ",")...)
	}
	r.client = apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	res, err := r.plan(ctx, include)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	res.DryRun = dryRun

	if q := recoverQuestion(res); q != "" && !dryRun {
		recoverPrint(stderr, res)
		if err := confirmAction(os.Stdin, stderr, q, yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		r.apply(ctx, res)
	}
	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() { recoverPrint(stdout, res) }); rc != exitOK {
		return rc
	}
	return recoverExit(res)
}

// plan reads what failed once. The window end it returns is reused for every later read.
func (r *recoverRunner) plan(ctx context.Context, include []string) (recoverResult, error) {
	rec, err := r.client.GetRecovery(ctx, r.query)
	if err != nil {
		return recoverResult{}, fmt.Errorf("read what failed: %w", err)
	}
	r.query.Since, r.query.Until = rec.Since, rec.Until
	res := recoverResult{Since: rec.Since, Until: rec.Until, Kinds: []recoverGroup{}}
	found := map[string]bool{}
	for _, k := range rec.Kinds {
		g := recoverGroup{Kind: sanitizeServerText(k.Kind), State: sanitizeServerText(k.State), Note: sanitizeServerText(k.Note), More: k.More, Items: []recoverRow{}}
		for _, it := range k.Items {
			found[it.ID] = true
			row := recoverNewRow(it)
			switch {
			case !slices.Contains(recoverKinds, it.Kind):
				row.Result, row.Detail = jobRFLeftOut, "this command does not know this kind, update it"
			case !it.CanRerun:
				row.Result, row.Detail = recoverBlockedResult(it), sanitizeServerText(it.BlockedText)
			case it.NeedsPick && !slices.Contains(include, it.ID):
				row.Result = recoverNeedsPick
				row.Detail = sanitizeServerText(it.PickText) + "; to rerun it add --include " + row.ID
			case it.Kind == recoverJob:
				if err := r.loadJob(ctx, &row); err != nil {
					return recoverResult{}, err
				}
			}
			g.Items = append(g.Items, row)
		}
		res.Kinds = append(res.Kinds, g)
	}
	for _, id := range include {
		if !found[id] {
			return recoverResult{}, newValidationError("--include %q is not in the list of failures", id)
		}
	}
	return res, nil
}

func recoverNewRow(it apiclient.RecoveryItem) recoverRow {
	effects := make([]string, 0, len(it.SideEffects))
	for _, e := range it.SideEffects {
		effects = append(effects, sanitizeServerText(e))
	}
	failure := []rune(sanitizeServerText(it.Failure))
	if len(failure) > recoverFailureRunes {
		failure = append(failure[:recoverFailureRunes], []rune("...")...)
	}
	return recoverRow{
		Kind: sanitizeServerText(it.Kind), ID: sanitizeServerText(it.ID), Name: sanitizeServerText(it.Name),
		App: sanitizeServerText(it.App), Database: sanitizeServerText(it.Database), FailedAt: it.FailedAt.UTC(),
		Failure: string(failure), Failures: it.Failures, SideEffects: effects, Result: jobRFPlanned, item: it,
	}
}

// recoverBlockedResult splits "nothing to do" from "the server will not allow it".
func recoverBlockedResult(it apiclient.RecoveryItem) string {
	switch it.Blocked {
	case "succeeded_since", "running", "newer_failure":
		return recoverAlreadyFine
	}
	return jobRFLeftOut
}

// loadJob reads the command, so the plan shows what will run and the start can check it did not change.
func (r *recoverRunner) loadJob(ctx context.Context, row *recoverRow) error {
	task, err := r.client.GetScheduledTask(ctx, row.item.App, row.item.ID)
	if err != nil {
		if jobRFStops(err) {
			return fmt.Errorf("read job %s: %w", row.Name, err)
		}
		row.Result, row.Detail = jobRFNotChecked, sanitizeServerText("could not read its command: "+err.Error())
		return nil
	}
	row.task, row.Command = task, jobRFCommand(task)
	return nil
}

func recoverQuestion(res recoverResult) string {
	var counts []string
	effects := map[string]bool{}
	for _, g := range res.Kinds {
		n := 0
		for i := range g.Items {
			if g.Items[i].Result != jobRFPlanned {
				continue
			}
			n++
			for _, e := range g.Items[i].SideEffects {
				effects[e] = true
			}
		}
		if n > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", n, g.Kind))
		}
	}
	if len(counts) == 0 {
		return ""
	}
	q := "Rerun " + strings.Join(counts, ", ")
	var warn []string
	for _, e := range []struct{ effect, text string }{
		{"runs_command", "commands run again in full"},
		{"sends_call", "calls are sent again"},
		{"deploys", "a pipeline can deploy the commit of an old run"},
		{"starts_pipelines", "other pipelines can start"},
	} {
		if effects[e.effect] {
			warn = append(warn, e.text)
		}
	}
	if len(warn) > 0 {
		q += " (" + strings.Join(warn, "; ") + ")"
	}
	return q
}

// apply reruns one item at a time in the server's order. A 403 is about its item only.
func (r *recoverRunner) apply(ctx context.Context, res recoverResult) {
	stopped := ""
	for _, g := range res.Kinds {
		for i := range g.Items {
			row := &g.Items[i]
			if row.Result != jobRFPlanned {
				continue
			}
			if ctx.Err() != nil {
				stopped = "an interrupt"
			}
			if stopped != "" {
				row.Result, row.Detail = jobRFNotTried, "stopped after "+stopped
				continue
			}
			if err := r.recoverOne(ctx, row); jobRFStops(err) {
				stopped = "the server answered " + strconv.Itoa(jobRFStatusCode(err))
			}
			line := row.Kind + " " + row.Name + ": " + row.Result
			if row.Detail != "" {
				line += ": " + row.Detail
			}
			_, _ = fmt.Fprintln(r.stderr, line)
		}
	}
}

var (
	errRecoverNotRead = errors.New("the server could not read this kind")
	errRecoverListCut = errors.New("it is not on the list, but the list is cut off")
)

// current reads the item again in the window of the plan. ok is false when it is no longer listed. A list
// that is cut off cannot say that, so a missing item is an error then.
func (r *recoverRunner) current(ctx context.Context, it apiclient.RecoveryItem) (now apiclient.RecoveryItem, ok bool, err error) {
	q := r.query
	q.Kinds = []string{it.Kind}
	if it.App != "" {
		q.App = it.App
	}
	rec, err := r.client.GetRecovery(ctx, q)
	if err != nil {
		return now, false, err
	}
	i := slices.IndexFunc(rec.Kinds, func(k apiclient.RecoveryKind) bool { return k.Kind == it.Kind })
	if i < 0 || rec.Kinds[i].State != "ok" {
		return now, false, errRecoverNotRead
	}
	j := slices.IndexFunc(rec.Kinds[i].Items, func(n apiclient.RecoveryItem) bool { return n.ID == it.ID })
	if j < 0 && rec.Kinds[i].More {
		return now, false, errRecoverListCut
	}
	if j < 0 {
		return now, false, nil
	}
	return rec.Kinds[i].Items[j], true, nil
}

// recoverOne checks that the item is still what the plan showed, then sends its rerun exactly once.
func (r *recoverRunner) recoverOne(ctx context.Context, row *recoverRow) error {
	now, listed, err := r.current(ctx, row.item)
	switch {
	case err != nil:
		row.Result, row.Detail = jobRFNotChecked, sanitizeServerText("not started, could not read it again: "+err.Error())
		return err
	case !listed:
		row.Result, row.Detail = recoverAlreadyFine, "no longer listed as failed"
		return nil
	case !now.CanRerun:
		row.Result, row.Detail = recoverBlockedResult(now), sanitizeServerText(now.BlockedText)
		return nil
	case !recoverSame(now, row.item):
		row.Result, row.Detail = jobRFLeftOut, "changed since the plan was shown, run again to see it"
		return nil
	}
	if row.item.Kind == recoverJob {
		return r.runJob(ctx, row)
	}
	watch, err := r.send(ctx, row)
	if err == nil {
		return r.watch(ctx, row, watch)
	}
	code := jobRFStatusCode(err)
	switch {
	case code == http.StatusConflict && (row.item.Kind == recoverFunction || row.item.Kind == recoverPipeline):
		row.Result, row.Detail = recoverAlreadyFine, sanitizeServerText(err.Error())
		return nil
	case code == http.StatusNotImplemented || (code >= http.StatusBadRequest && code < http.StatusInternalServerError):
		row.Result, row.Detail = jobRFRefused, sanitizeServerText(err.Error())
		return err
	}
	return r.afterLostAnswer(ctx, row, err)
}

func recoverSame(now, shown apiclient.RecoveryItem) bool {
	return now.RunID == shown.RunID && now.TargetID == shown.TargetID && now.FailedAt.Equal(shown.FailedAt) &&
		now.NeedsPick == shown.NeedsPick && slices.Equal(now.PickReasons, shown.PickReasons) && slices.Equal(now.SideEffects, shown.SideEffects) && reflect.DeepEqual(now.Rerun, shown.Rerun)
}

// recoverWatch reads the state of one started rerun: its status, and the error text if it has one.
type recoverWatch func(context.Context) (status, detail string, err error)

func (r *recoverRunner) send(ctx context.Context, row *recoverRow) (recoverWatch, error) {
	it := row.item
	switch it.Kind {
	case recoverControlPlane:
		return r.sendControlPlane(ctx, row)
	case recoverMail:
		return r.sendMail(ctx, row)
	case recoverBackup:
		if it.Service != "" {
			return r.sendComposeBackup(ctx, row)
		}
		var b apiclient.BackupHistoryResource
		var err error
		if it.Database != "" {
			b, err = r.client.TriggerBackup(ctx, it.Database, it.TargetID)
		} else {
			b, err = r.client.TriggerVolumeBackup(ctx, it.App, it.Volume, it.TargetID)
		}
		row.NewID = sanitizeServerText(b.ID)
		return r.watchBackup(it, b.ID), err
	case recoverFunction:
		return r.watchFunction(it), r.client.RetryFunctionInvocation(ctx, it.ID)
	case recoverWebhook:
		d, err := r.client.ReplayEventWebhookDelivery(ctx, it.ID)
		return r.watchWebhook(it, d.WebhookID), err
	case recoverPipeline:
		row.LogCommand = fmt.Sprintf("%s pipelines logs %s %s", r.prog, row.App, row.ID)
		_, err := r.client.RerunFailedPipelineRun(ctx, it.App, it.ID)
		return r.watchPipeline(it), err
	}
	return nil, fmt.Errorf("unknown kind %s", row.Kind)
}

// afterLostAnswer reads the item once more: the rerun may have landed, and it is never sent a second time.
func (r *recoverRunner) afterLostAnswer(ctx context.Context, row *recoverRow, sendErr error) error {
	now, listed, err := r.current(ctx, row.item)
	switch {
	case err != nil:
		row.Result, row.Detail = jobRFUnclear, sanitizeServerText("not sent again, state not checked: "+sendErr.Error())
		return err
	case listed && (now.CanRerun || recoverBlockedResult(now) != recoverAlreadyFine):
		row.Result, row.Detail = jobRFUnclear, sanitizeServerText("still listed as failed, not sent again: "+sendErr.Error())
		return nil
	}
	row.Result, row.Detail = jobRFStarted, "confirmed by reading it again"
	if r.wait {
		row.Result, row.Detail = jobRFUnclear, "started, result not checked because the answer was lost"
	}
	return nil
}

// runJob starts a job through the checks run-failed uses. It does not ask for a failed last run,
// because a missed run leaves the last run as it was.
func (r *recoverRunner) runJob(ctx context.Context, row *recoverRow) error {
	app, id := row.item.App, row.item.ID
	job := jobRFRow{App: row.App, Job: row.Name, JobID: row.ID, Command: row.Command, rawApp: app, task: row.task}
	defer func() {
		row.Result, row.Detail, row.NewID, row.LogCommand = job.Result, job.Detail, job.RunID, job.LogCommand
	}()

	now, err := r.client.GetScheduledTask(ctx, app, id)
	if err != nil {
		job.Result, job.Detail = jobRFNotChecked, sanitizeServerText("not started, could not read the job again: "+err.Error())
		return err
	}
	if why := jobRFExcluded(now); why != "" {
		job.Result, job.Detail = jobRFLeftOut, why
		return nil
	}
	if !slices.Equal(now.Command, row.task.Command) || now.Mode != row.task.Mode || !reflect.DeepEqual(now.HTTP, row.task.HTTP) {
		job.Result, job.Detail = jobRFLeftOut, "changed since the plan was shown, run again to see it"
		return nil
	}
	before, err := r.client.ListJobRuns(ctx, app, id, "", jobRFHistory)
	if err != nil {
		job.Result, job.Detail = jobRFNotChecked, sanitizeServerText("not started, could not read its history: "+err.Error())
		return err
	}
	known := map[string]bool{}
	for _, run := range before {
		if run.Status == jobRunRunning || run.Status == jobRunQueued {
			job.Result, job.Detail = recoverAlreadyFine, "a run is already "+run.Status
			return nil
		}
		known[run.ID] = true
	}
	started, err := r.client.RunScheduledTask(ctx, app, id)
	if err == nil {
		return r.settle(ctx, &job, started.RunID)
	}
	code := jobRFStatusCode(err)
	if code == http.StatusNotImplemented || (code >= http.StatusBadRequest && code < http.StatusInternalServerError) {
		job.Result, job.Detail = jobRFRefused, sanitizeServerText(err.Error())
		return err
	}
	return r.afterUnclear(ctx, &job, known, err)
}

func (r *recoverRunner) watchBackup(it apiclient.RecoveryItem, id string) recoverWatch {
	return func(ctx context.Context) (string, string, error) {
		opts := apiclient.ListBackupsOptions{Limit: recoverHistory}
		var rows []apiclient.BackupHistoryResource
		var err error
		if it.Database != "" {
			rows, err = r.client.ListBackups(ctx, it.Database, opts)
		} else {
			rows, err = r.client.ListVolumeBackups(ctx, it.App, it.Volume, opts)
		}
		for _, b := range rows {
			if b.ID == id {
				return b.Status, b.Error, err
			}
		}
		return "", "", err
	}
}

func (r *recoverRunner) watchFunction(it apiclient.RecoveryItem) recoverWatch {
	return func(ctx context.Context) (string, string, error) {
		calls, err := r.client.ListQueuedFunctionCalls(ctx, it.App, "", recoverHistory)
		for _, c := range calls {
			if c.ID == it.ID {
				return c.Status, c.LastError, err
			}
		}
		return "", "", err
	}
}

func (r *recoverRunner) watchWebhook(it apiclient.RecoveryItem, webhookID string) recoverWatch {
	return func(ctx context.Context) (string, string, error) {
		rows, err := r.client.ListEventWebhookDeliveries(ctx, webhookID)
		for _, d := range rows {
			if d.ID == it.ID {
				return d.State, d.LastError, err
			}
		}
		return "", "", err
	}
}

func (r *recoverRunner) watchPipeline(it apiclient.RecoveryItem) recoverWatch {
	return func(ctx context.Context) (string, string, error) {
		run, err := r.client.GetPipelineRun(ctx, it.App, it.ID)
		// The run keeps its id, so a result no newer than the listed failure is the old one.
		if err != nil || (run.FinishedAt != nil && !run.FinishedAt.After(it.FailedAt)) {
			return "", "", err
		}
		return run.Status, run.Reason, nil
	}
}

// watch reports "started", or with --wait how this rerun ended.
func (r *recoverRunner) watch(ctx context.Context, row *recoverRow, read recoverWatch) error {
	row.Result = jobRFStarted
	if !r.wait {
		return nil
	}
	waitCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	last := ""
	var readErr error
	for {
		status, detail, err := read(waitCtx)
		if waitCtx.Err() == nil {
			last, readErr = status, err
		}
		switch {
		case jobRFStops(err):
			row.Result, row.Detail = jobRFUnclear, sanitizeServerText("started, result not checked: "+err.Error())
			return err
		case err != nil:
		case status == "succeeded" || status == "done" || status == "delivered":
			row.Result = jobRFSucceeded
			return nil
		case status == "failed" || status == "dead" || status == "cancelled" || status == "skipped":
			row.Result, row.Detail = jobRFFailed, sanitizeServerText("ended as "+status)
			if detail != "" {
				row.Detail += ": " + sanitizeServerText(detail)
			}
			return nil
		}
		select {
		case <-waitCtx.Done():
			switch {
			case readErr != nil:
				row.Result, row.Detail = jobRFUnclear, sanitizeServerText("started, result not checked: "+readErr.Error())
			case last == "":
				row.Result, row.Detail = jobRFUnclear, "started, but its record was not found"
			default:
				row.Result, row.Detail = jobRFStillRunning, sanitizeServerText("last status "+last)
			}
			return nil
		case <-time.After(r.poll):
		}
	}
}

func recoverExit(res recoverResult) int {
	var results []string
	for _, g := range res.Kinds {
		if g.State == "not_checked" {
			return exitAPIError
		}
		for i := range g.Items {
			results = append(results, g.Items[i].Result)
		}
	}
	has := func(want ...string) bool {
		return slices.ContainsFunc(results, func(s string) bool { return slices.Contains(want, s) })
	}
	switch {
	case has(jobRFRefused, jobRFUnclear, jobRFNotChecked, jobRFNotTried):
		return exitAPIError
	case has(jobRFFailed, jobRFSkipped):
		return exitDeployFailed
	case has(jobRFStillRunning):
		return exitDeployTimeout
	}
	return exitOK
}

func recoverPrint(w io.Writer, res recoverResult) {
	_, _ = fmt.Fprintf(w, "failed from %s to %s, as far as you can see:\n", res.Since.Format(time.RFC3339), res.Until.Format(time.RFC3339))
	listed := false
	for _, g := range res.Kinds {
		if g.State != "ok" {
			_, _ = fmt.Fprintf(w, "\n%s: %s, %s\n", g.Kind, strings.ReplaceAll(g.State, "_", " "), g.Note)
			continue
		}
		if len(g.Items) == 0 && !g.More {
			continue
		}
		listed = true
		_, _ = fmt.Fprintf(w, "\n%s:\n", g.Kind)
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tFAILED AT\tFAILURE\tRERUN DOES\tRESULT\tDETAIL")
		for i := range g.Items {
			row := &g.Items[i]
			does := strings.Join(row.SideEffects, ", ")
			if row.Command != "" {
				does += ": " + row.Command
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", row.ID, row.Name, row.FailedAt.Format(time.RFC3339), row.Failure, does, row.Result, row.Detail)
		}
		_ = tw.Flush()
		if g.More {
			hint := "there may be more, use a shorter window"
			// Webhooks and database backups belong to no app, so --app would hide them.
			if g.Kind != recoverWebhook && g.Kind != recoverBackup && g.Kind != recoverControlPlane {
				hint += " or --app"
			}
			_, _ = fmt.Fprintln(w, hint)
		}
	}
	if !listed {
		_, _ = fmt.Fprintln(w, "no failures found in what was checked")
	}
}

func recoverUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s recover [--since 24h] [--until TIME] [--kind KIND] [--app NAME] [--include ID] [--dry-run] [--yes] [--wait]
  %[1]s recover interrupted [list|start|finish|put-back|again] [app]

Lists what failed in a time window and reruns it after one confirmation,
one item at a time: backups (databases, volumes, this server, mail),
scheduled jobs, function calls, webhook deliveries, then pipeline runs. What succeeded since, is running or is
switched off is not started. A rerun is never sent twice.

A pipeline run that deploys, or that can start other pipelines, needs your
pick: it is only rerun when you name it with --include.

Flags:
  --since string            an age such as 2h or 3d, or an RFC3339 time with its zone (default %[6]s)
  --until string            end of the window, same form (default: now)
  --kind string             only these kinds, repeatable or a comma list: backup, control_plane,
                            mail, job, function, webhook, pipeline
  --app string              only this app
  --include string          also rerun this item id although it needs your pick, repeatable
  --dry-run                 print the plan and start nothing
  --yes                     do not ask for confirmation
  --wait                    wait for each rerun and report its result
  --wait-timeout duration   how long to wait for one rerun (default %[7]s)
  --poll duration           status poll interval with --wait (default %[8]s)
  --token string            API token (default: %[2]s env var, then the credentials file)
  --api-url string          control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string          named credentials profile to read (overrides %[5]s, default "default")
  --json                    print one JSON document to stdout, nothing else
  --output string           output format: json, ndjson, yaml, table, wide, text or name
  --query string            JMESPath expression to filter the result before printing
  -h, --help                show this help

Exit codes: %[9]d something was refused, unclear or not checked, %[10]d a rerun
did not succeed, %[11]d a rerun was still running when the wait ended.
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, envProfile, jobRFDefaultSince, jobRFDefaultWait, jobRFDefaultPoll, exitAPIError, exitDeployFailed, exitDeployTimeout)
}

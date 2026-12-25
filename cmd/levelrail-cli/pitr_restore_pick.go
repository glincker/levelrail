package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	pitrEngineMongo    = "mongodb"
	pitrEnginePostgres = "postgres"
	pitrBackupPage     = 100
	pitrBackupMaxPages = 20
	pitrLocalLayout    = "2006-01-02 15:04:05 MST -07:00"
)

// pitrRestorePlan is what a restore with a picked backup will do, shown before anything starts.
type pitrRestorePlan struct {
	DryRun             bool     `json:"dry_run"`
	Database           string   `json:"database"`
	Engine             string   `json:"engine"`
	BaseBackupID       string   `json:"base_backup_id"`
	BaseBackupStarted  string   `json:"base_backup_started_at"`
	BaseBackupFinished string   `json:"base_backup_finished_at"`
	TargetTime         string   `json:"target_time"`
	TargetTimeLocal    string   `json:"target_time_local"`
	WindowStart        string   `json:"window_start"`
	WindowEnd          string   `json:"window_end"`
	RestoreAs          string   `json:"restore_as,omitempty"`
	Effect             string   `json:"effect"`
	Notes              []string `json:"notes,omitempty"`
}

type pitrCandidate struct {
	ID, Started, Finished string
}

// pitrWindow is the range a target may fall in, and which backups are usable for it.
type pitrWindow struct {
	start, end time.Time
	mongo      bool
}

// planPITRRestore reads the server's window and backups and picks one, or refuses. It never writes.
func planPITRRestore(ctx context.Context, client *Client, prog, name, when, restoreAs string, now time.Time) (pitrRestorePlan, error) {
	// ref: 4cf75e0b76ad
	var plan pitrRestorePlan
	target, err := parseTravelTime(when, now)
	if err != nil {
		return plan, newValidationError("--target-time: %s; a time needs a zone (Z or an offset such as +02:00)", err.Error())
	}
	target = target.UTC().Truncate(time.Second)

	status, err := client.GetPITRStatus(ctx, name)
	if err != nil {
		return plan, fmt.Errorf("get pitr status for database %q: %w", name, sanitizedAPIError(err))
	}
	engine := sanitizeServerText(status.Engine)
	if restoreAs == "" {
		inPlaceRefused := len(status.RestoreModes) > 0 && !slices.Contains(status.RestoreModes, "in_place")
		if status.RestoreMode == "new_database" || engine == pitrEngineMongo || inPlaceRefused {
			return plan, newValidationError("database %q (%s) can only be restored into a new database: pass --restore-as NEW_NAME", name, engine)
		}
	}

	var win pitrWindow
	var gaps []apiclient.OplogGap
	if engine == pitrEngineMongo {
		win, gaps, err = mongoPITRWindow(ctx, client, name)
	} else {
		win, err = sqlPITRWindow(name, status)
	}
	if err != nil {
		return plan, err
	}
	if err := checkPITRTarget(win, gaps, target, now); err != nil {
		return plan, err
	}

	var all []pitrCandidate
	// The SQL window starts at a finished base backup, so finding none means the server's list was cut.
	cut := !win.mongo
	if win.mongo {
		all, cut, err = mongoPITRCandidates(ctx, client, name, win, target)
	} else {
		all, err = baseBackupCandidates(ctx, client, name)
	}
	if err != nil {
		return plan, err
	}
	picked, err := pickPITRBackup(prog, name, all, win, target, cut)
	if err != nil {
		return plan, err
	}
	var notes []string
	if !win.mongo {
		notes = append(notes, "gaps in the archived log are checked only by the server, during the restore")
	}
	if engine == pitrEnginePostgres {
		note, err := checkEarlierRestores(ctx, client, prog, name, restoreAs, picked, all)
		if err != nil {
			return plan, err
		}
		if note != "" {
			notes = append(notes, note)
		}
	}

	effect := fmt.Sprintf("database %q is only read and stays as it is; the result goes into a new database %q", name, restoreAs)
	if restoreAs == "" {
		effect = fmt.Sprintf("the present data of database %q is REPLACED: everything written after the target time is lost (--restore-as NEW_NAME keeps it)", name)
	}
	return pitrRestorePlan{
		Database: name, Engine: engine,
		BaseBackupID: picked.ID, BaseBackupStarted: sanitizeServerText(picked.Started), BaseBackupFinished: sanitizeServerText(picked.Finished),
		TargetTime: target.Format(time.RFC3339), TargetTimeLocal: target.Local().Format(pitrLocalLayout),
		WindowStart: win.start.UTC().Format(time.RFC3339), WindowEnd: win.end.UTC().Format(time.RFC3339),
		RestoreAs: restoreAs, Effect: effect, Notes: notes,
	}, nil
}

func parsePITRWindow(name, start, end string) (pitrWindow, error) {
	s, serr := time.Parse(time.RFC3339, start)
	e, eerr := time.Parse(time.RFC3339, end)
	if serr != nil || eerr != nil {
		return pitrWindow{}, newValidationError("the server reports no recoverable window for database %q, not choosing a backup", name)
	}
	return pitrWindow{start: s, end: e}, nil
}

func sqlPITRWindow(name string, status apiclient.PITRStatusResource) (pitrWindow, error) {
	switch {
	case !status.Enabled:
		return pitrWindow{}, newValidationError("point-in-time restore is not enabled for database %q", name)
	case status.WindowError != "":
		return pitrWindow{}, newValidationError("the recoverable window of database %q cannot be read: %s", name, sanitizeServerText(status.WindowError))
	case !status.HasBaseBackup:
		return pitrWindow{}, newValidationError("database %q has no succeeded base backup to restore from", name)
	}
	return parsePITRWindow(name, status.WindowStart, status.WindowEnd)
}

// mongoPITRWindow is the captured oplog range, which is unbroken from captured_start on.
func mongoPITRWindow(ctx context.Context, client *Client, name string) (pitrWindow, []apiclient.OplogGap, error) {
	c, err := client.GetOplogCapture(ctx, name)
	if err != nil {
		return pitrWindow{}, nil, fmt.Errorf("get oplog capture for database %q: %w", name, sanitizedAPIError(err))
	}
	switch {
	case c.WindowError != "":
		return pitrWindow{}, nil, newValidationError("the captured range of database %q cannot be read: %s", name, sanitizeServerText(c.WindowError))
	case !c.RestoreAvailable:
		return pitrWindow{}, nil, newValidationError("database %q has no captured oplog this server can restore from", name)
	}
	win, err := parsePITRWindow(name, c.CapturedStart, c.CapturedEnd)
	win.mongo = true
	return win, c.Gaps, err
}

func checkPITRTarget(win pitrWindow, gaps []apiclient.OplogGap, target, now time.Time) error {
	window := fmt.Sprintf("the possible window is %s to %s (UTC)", win.start.UTC().Format(time.RFC3339), win.end.UTC().Format(time.RFC3339))
	if target.After(now) {
		return newValidationError("target time %s is in the future; %s", target.Format(time.RFC3339), window)
	}
	for _, g := range gaps {
		from, ferr := time.Parse(time.RFC3339, g.From)
		to, terr := time.Parse(time.RFC3339, g.To)
		if ferr == nil && terr == nil && !target.Before(from) && target.Before(to) {
			return newValidationError("target time %s falls in a gap of the captured oplog (%s to %s), that history is lost; %s",
				target.Format(time.RFC3339), from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339), window)
		}
	}
	if target.Before(win.start) || target.After(win.end) {
		return newValidationError("target time %s is outside the recoverable window; %s", target.Format(time.RFC3339), window)
	}
	return nil
}

func baseBackupCandidates(ctx context.Context, client *Client, name string) ([]pitrCandidate, error) {
	list, err := client.ListBaseBackups(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("list base backups for database %q: %w", name, sanitizedAPIError(err))
	}
	var out []pitrCandidate
	for _, b := range list {
		if b.Status == "succeeded" {
			out = append(out, pitrCandidate{b.ID, b.StartedAt, b.FinishedAt})
		}
	}
	return out, nil
}

// checkEarlierRestores guards against a base backup from an abandoned timeline. A succeeded restore does not
// record whether it was in place, so any later one stops an in-place start and is noted for a new database.
func checkEarlierRestores(ctx context.Context, client *Client, prog, name, restoreAs string, picked pitrCandidate, all []pitrCandidate) (string, error) {
	restores, err := client.ListPITRRestores(ctx, name)
	if err != nil {
		return "earlier restores could not be read, so it is not checked that this backup is newer than the last in-place restore: " +
			sanitizeServerText(err.Error()), nil
	}
	started, serr := time.Parse(time.RFC3339, picked.Started)
	for _, r := range restores {
		if r.Status != "succeeded" {
			continue
		}
		finished, ferr := time.Parse(time.RFC3339, r.FinishedAt)
		if serr == nil && ferr == nil && !finished.After(started) {
			continue
		}
		reason := fmt.Sprintf("point-in-time restore %s succeeded after base backup %s started; if it was in place, that backup is on an abandoned timeline and the restore fails",
			sanitizeServerText(r.ID), sanitizeServerText(picked.ID))
		if restoreAs != "" {
			return reason, nil
		}
		return "", newValidationError("not starting: %s with the database down. Take a new base backup (\"%s pitr base-backups trigger %s\"), restore with --restore-as, or pass --base-backup ID, one of:\n%s",
			reason, prog, name, pitrCandidateLines(all))
	}
	return "", nil
}

func pitrCandidateLines(all []pitrCandidate) string {
	lines := make([]string, 0, len(all))
	for _, c := range all {
		finished := c.Finished
		if finished == "" {
			finished = "unknown"
		}
		lines = append(lines, fmt.Sprintf("  %s  started %s  finished %s", sanitizeServerText(c.ID), sanitizeServerText(c.Started), sanitizeServerText(finished)))
	}
	return strings.Join(lines, "\n")
}

// mongoPITRCandidates pages back, newest first, until a backup finished before target or the range is passed.
// The bool result reports that paging stopped before either.
func mongoPITRCandidates(ctx context.Context, client *Client, name string, win pitrWindow, target time.Time) ([]pitrCandidate, bool, error) {
	var out []pitrCandidate
	before := ""
	for range pitrBackupMaxPages {
		page, err := client.ListBackups(ctx, name, apiclient.ListBackupsOptions{Limit: pitrBackupPage, Before: before})
		if err != nil {
			return nil, false, fmt.Errorf("list backups for database %q: %w", name, sanitizedAPIError(err))
		}
		found := false
		for _, b := range page {
			started, serr := time.Parse(time.RFC3339, b.StartedAt)
			if b.Status != "succeeded" || (b.ResourceKind != "" && b.ResourceKind != "database") || serr != nil || !started.After(win.start) {
				continue
			}
			out = append(out, pitrCandidate{b.ID, b.StartedAt, b.FinishedAt})
			done, derr := time.Parse(time.RFC3339, b.FinishedAt)
			found = found || (derr == nil && done.Before(target))
		}
		if found || len(page) == 0 {
			return out, false, nil
		}
		next := page[len(page)-1].StartedAt
		last, perr := time.Parse(time.RFC3339, next)
		if perr == nil && !last.After(win.start) {
			return out, false, nil
		}
		if perr != nil || next == before {
			break
		}
		before = next
	}
	return out, true, nil
}

// pickPITRBackup takes the newest backup finished before target (MongoDB: newest started, as the dashboard does)
// and refuses when a tie or a missing finish time could make another one the right choice.
func pickPITRBackup(prog, name string, all []pitrCandidate, win pitrWindow, target time.Time, cut bool) (pitrCandidate, error) {
	var best pitrCandidate
	var bestKey, bestStarted time.Time
	var tied, unknown []pitrCandidate
	var unknownStarted []time.Time
	for _, c := range all {
		started, serr := time.Parse(time.RFC3339, c.Started)
		finished, ferr := time.Parse(time.RFC3339, c.Finished)
		if ferr != nil {
			if serr != nil || !started.After(target) {
				unknown = append(unknown, c)
				unknownStarted = append(unknownStarted, started)
			}
			continue
		}
		// Recovery cannot reach a time before the backup ended; MongoDB needs it strictly earlier.
		if finished.After(target) || (win.mongo && !finished.Before(target)) {
			continue
		}
		key := finished
		if win.mongo {
			key = started
		}
		switch {
		case best.ID == "" || key.After(bestKey):
			best, bestKey, bestStarted, tied = c, key, started, nil
		case key.Equal(bestKey):
			tied = append(tied, c)
		}
	}
	var doubt []pitrCandidate
	for i, c := range unknown {
		if best.ID == "" || unknownStarted[i].IsZero() || unknownStarted[i].After(bestStarted) {
			doubt = append(doubt, c)
		}
	}
	if best.ID == "" && len(doubt) == 0 {
		if cut {
			return best, newValidationError("the list of backups of database %q read here was cut before one that finished before %s; pass --base-backup ID", name, target.Format(time.RFC3339))
		}
		return best, newValidationError("no succeeded backup of database %q finished before %s and lies in the recoverable range", name, target.Format(time.RFC3339))
	}
	if best.ID != "" && len(tied)+len(doubt) == 0 {
		return best, nil
	}
	if best.ID != "" {
		doubt = append(append([]pitrCandidate{best}, tied...), doubt...)
	}
	return pitrCandidate{}, newValidationError("cannot tell which backup is the right start, not choosing; run \"%s pitr restore %s\" again with --base-backup ID, one of:\n%s",
		prog, name, pitrCandidateLines(doubt))
}

func printPITRPlan(w io.Writer, p pitrRestorePlan) {
	_, _ = fmt.Fprintf(w, "backup:       %s (finished %s)\n", sanitizeServerText(p.BaseBackupID), p.BaseBackupFinished)
	_, _ = fmt.Fprintf(w, "target (UTC): %s\n", p.TargetTime)
	_, _ = fmt.Fprintf(w, "target local: %s\n", p.TargetTimeLocal)
	_, _ = fmt.Fprintf(w, "window (UTC): %s to %s\n", p.WindowStart, p.WindowEnd)
	_, _ = fmt.Fprintf(w, "effect:       %s\n", p.Effect)
	for _, n := range p.Notes {
		_, _ = fmt.Fprintf(w, "note:         %s\n", n)
	}
}

// sanitizedAPIError strips terminal control sequences from a server message and keeps the error type.
func sanitizedAPIError(err error) error {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		apiErr.Message = sanitizeServerText(apiErr.Message)
	}
	return err
}

// pitrStartUnclear reports a failed start the server may still have accepted: no answer, or a 5xx.
func pitrStartUnclear(err error) bool {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode >= http.StatusInternalServerError && apiErr.StatusCode != http.StatusNotImplemented
	}
	var dry *apiclient.DryRunError
	return !errors.As(err, &dry)
}

// reportPITRStartError never retries; for an unclear start it says how to check first.
func reportPITRStartError(prog, name, restoreAs, target string, stdout, stderr io.Writer, jsonOut bool, err error) int {
	err = sanitizedAPIError(err)
	if !pitrStartUnclear(err) {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore database %q to %q: %w", name, target, err))
	}
	check := fmt.Sprintf("\"%s pitr restores %s\"", prog, name)
	if restoreAs != "" {
		check += fmt.Sprintf(" and whether database %q exists", restoreAs)
	}
	note := "unclear: the restore may have started. Do not run it again before you check " + check
	_, _ = fmt.Fprintln(stderr, note)
	return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore database %q to %q: %s: %w", name, target, note, err))
}

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	fnFieldTimeout     = "timeout"
	fnFieldConcurrency = "concurrency"
	fnFieldMemory      = "memory"

	fnCopyUpdated     = "updated"
	fnCopyUnchanged   = "unchanged"
	fnCopySkipped     = "skipped"
	fnCopyFailed      = "failed"
	fnCopyUnconfirmed = "unconfirmed"
	fnCopyNotSent     = "not_sent"
	fnCopyRefused     = "refused"

	fnMemoryNote = "A memory limit applies to the running container when Docker allows it, otherwise at the next restart."
)

var fnCopyFields = []string{fnFieldTimeout, fnFieldConcurrency, fnFieldMemory}

type fnCopyChange struct {
	Field string `json:"field"`
	Old   int64  `json:"old"`
	New   int64  `json:"new"`
}

type fnCopyRow struct {
	Function string         `json:"function"`
	Changes  []fnCopyChange `json:"changes"`
	Result   string         `json:"result,omitempty"`
	Reason   string         `json:"reason,omitempty"`
}

type fnCopyReport struct {
	Source string       `json:"source"`
	DryRun bool         `json:"dry_run"`
	Rows   []*fnCopyRow `json:"rows"`
}

func fnSettingValue(s apiclient.FunctionSettings, field string) int64 {
	// ref: dcfec1864516
	switch field {
	case fnFieldTimeout:
		return int64(s.RequestTimeoutSeconds)
	case fnFieldConcurrency:
		return int64(s.MaxConcurrency)
	default:
		return s.MemoryBytes
	}
}

func fnSettingText(field string, v int64) string {
	switch {
	case v == 0 && field == fnFieldMemory:
		return "no limit"
	case v == 0:
		return "server default"
	case field == fnFieldTimeout:
		return fmt.Sprintf("%ds", v)
	case field == fnFieldMemory:
		return fmt.Sprintf("%d bytes", v)
	default:
		return fmt.Sprintf("%d", v)
	}
}

// checkSwapFitsMemory refuses a block the container runtime would reject: swap is memory plus swap combined.
func checkSwapFitsMemory(res apiclient.ServiceResources) error {
	if res.SwapMemoryBytes > 0 && (res.MemoryBytes == 0 || res.SwapMemoryBytes < res.MemoryBytes) {
		return newValidationError("the swap limit (memory plus swap, %d bytes) does not fit a memory limit of %d bytes: change it with apps scale --swap-memory first", res.SwapMemoryBytes, res.MemoryBytes)
	}
	return nil
}

// setFunctionMemory changes only the memory limit; resources are replaced whole, so the rest is read first.
func setFunctionMemory(ctx context.Context, client *Client, name string, bytes int64) error {
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return err
	}
	res := apiclient.ServiceResources{}
	if app.Resources != nil {
		res = *app.Resources
	}
	res.MemoryBytes = bytes
	if err := checkSwapFitsMemory(res); err != nil {
		return err
	}
	_, err = client.UpdateAppFields(ctx, name, apiclient.AppFieldsUpdate{Resources: &res})
	return err
}

func fnCopyMatches(s apiclient.FunctionSettings, changes []fnCopyChange, pick func(fnCopyChange) int64) bool {
	for _, c := range changes {
		if fnSettingValue(s, c.Field) != pick(c) {
			return false
		}
	}
	return true
}

// fnMemoryBlock says why name cannot take the memory limit want, empty when nothing known stands in the way.
func fnMemoryBlock(ctx context.Context, client *Client, name string, want int64) (string, error) {
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return "", err
	}
	// Swap is memory plus swap combined, so it cannot sit below the memory limit.
	if r := app.Resources; r != nil && r.SwapMemoryBytes > 0 && (want == 0 || r.SwapMemoryBytes < want) {
		return fmt.Sprintf("its swap limit (memory plus swap, %d bytes) does not fit that memory limit", r.SwapMemoryBytes), nil
	}
	p, err := client.GetAppProtection(ctx, name)
	if err != nil && apiStatusOf(err) != http.StatusNotImplemented {
		return "", err
	}
	if p.Protected {
		return "the app is protected", nil
	}
	if app.EnvironmentID == "" {
		return "", nil
	}
	envs, err := client.ListAllEnvironments(ctx)
	if status := apiStatusOf(err); err != nil && (status == 0 || status == http.StatusUnauthorized || status == http.StatusTooManyRequests) {
		return "", err
	}
	for _, e := range envs {
		if e.ID == app.EnvironmentID && e.Protected {
			return "the app is in a protected environment", nil
		}
	}
	return "", nil
}

func fnMemoryChange(changes []fnCopyChange) (int64, bool) {
	for _, c := range changes {
		if c.Field == fnFieldMemory {
			return c.New, true
		}
	}
	return 0, false
}

// fnCopyWrite sends the memory first, because it is the write a server can refuse, then the limits.
func fnCopyWrite(ctx context.Context, client *Client, row *fnCopyRow) error {
	var u apiclient.FunctionSettingsUpdate
	for _, c := range row.Changes {
		v := int(c.New)
		switch c.Field {
		case fnFieldTimeout:
			u.RequestTimeoutSeconds = &v
		case fnFieldConcurrency:
			u.MaxConcurrency = &v
		}
	}
	memory, hasMemory := fnMemoryChange(row.Changes)
	if hasMemory {
		if err := setFunctionMemory(ctx, client, row.Function, memory); err != nil {
			return fmt.Errorf("save memory limit: %w", err)
		}
	}
	if u.RequestTimeoutSeconds == nil && u.MaxConcurrency == nil {
		return nil
	}
	if _, err := client.SetFunctionSettings(ctx, row.Function, u); err != nil {
		if hasMemory {
			return fmt.Errorf("the memory limit was saved, the request limits were not: %w", err)
		}
		return fmt.Errorf("save request limits: %w", err)
	}
	return nil
}

// fnCopyApply writes one function after another and returns the error that ended the run.
func fnCopyApply(ctx context.Context, client *Client, rep *fnCopyReport) error {
	var stop error
	for _, row := range rep.Rows {
		if row.Result != "" {
			continue
		}
		if stop != nil {
			row.Result = fnCopyNotSent
			continue
		}
		now, err := client.GetFunctionSettings(ctx, row.Function)
		if err != nil {
			row.Result, row.Reason = fnCopyFailed, sanitizeServerText(err.Error())
			if status := apiStatusOf(err); status == 0 || stopsRun(status) {
				stop = err
			}
			continue
		}
		if !fnCopyMatches(now, row.Changes, func(c fnCopyChange) int64 { return c.Old }) {
			row.Result, row.Reason = fnCopySkipped, "its settings changed after the plan was made"
			continue
		}
		if want, ok := fnMemoryChange(row.Changes); ok {
			reason, err := fnMemoryBlock(ctx, client, row.Function, want)
			if err != nil {
				row.Result, row.Reason = fnCopyFailed, sanitizeServerText(err.Error())
				if status := apiStatusOf(err); status == 0 || stopsRun(status) {
					stop = err
				}
				continue
			}
			if reason != "" {
				row.Result, row.Reason = fnCopySkipped, reason
				continue
			}
		}
		err = fnCopyWrite(ctx, client, row)
		if err == nil {
			row.Result = fnCopyUpdated
			continue
		}
		row.Result, row.Reason = fnCopyFailed, sanitizeServerText(err.Error())
		var dry *apiclient.DryRunError
		if stopsRun(apiStatusOf(err)) || errors.As(err, &dry) {
			stop = err
		}
		if unclearWrite(err) {
			back, rerr := client.GetFunctionSettings(ctx, row.Function)
			if rerr == nil && fnCopyMatches(back, row.Changes, func(c fnCopyChange) int64 { return c.New }) {
				row.Result, row.Reason = fnCopyUpdated, "confirmed by reading it back"
			} else {
				row.Result, stop = fnCopyUnconfirmed, err
			}
		}
	}
	return stop
}

func fnCopyPlan(ctx context.Context, client *Client, source string, targets, fields []string) (*fnCopyReport, error) {
	from, err := client.GetFunctionSettings(ctx, source)
	if err != nil {
		return nil, fmt.Errorf("get settings of %q: %w", source, err)
	}
	rep := &fnCopyReport{Source: source, Rows: []*fnCopyRow{}}
	for _, name := range targets {
		row := &fnCopyRow{Function: name, Changes: []fnCopyChange{}}
		rep.Rows = append(rep.Rows, row)
		cur, err := client.GetFunctionSettings(ctx, name)
		if err != nil {
			if status := apiStatusOf(err); status == 0 || stopsRun(status) {
				return nil, fmt.Errorf("get settings of %q: %w", name, err)
			}
			row.Result, row.Reason = fnCopyFailed, sanitizeServerText(err.Error())
			continue
		}
		for _, f := range fields {
			if old, want := fnSettingValue(cur, f), fnSettingValue(from, f); old != want {
				row.Changes = append(row.Changes, fnCopyChange{Field: f, Old: old, New: want})
			}
		}
		if len(row.Changes) == 0 {
			row.Result = fnCopyUnchanged
		}
		if want, ok := fnMemoryChange(row.Changes); ok {
			reason, err := fnMemoryBlock(ctx, client, name, want)
			if err != nil {
				if status := apiStatusOf(err); status == 0 || stopsRun(status) {
					return nil, fmt.Errorf("check %q: %w", name, err)
				}
				row.Result, row.Reason = fnCopyFailed, sanitizeServerText(err.Error())
			} else if reason != "" {
				row.Result, row.Reason = fnCopyRefused, reason
			}
		}
	}
	return rep, nil
}

func fnCopyPrintPlan(out io.Writer, rep *fnCopyReport) {
	for _, row := range rep.Rows {
		if row.Result != "" {
			_, _ = fmt.Fprintf(out, "%s: %s %s\n", row.Function, row.Result, row.Reason)
			continue
		}
		for _, c := range row.Changes {
			_, _ = fmt.Fprintf(out, "%s: %s %s -> %s\n", row.Function, c.Field, fnSettingText(c.Field, c.Old), fnSettingText(c.Field, c.New))
		}
	}
	if slices.ContainsFunc(rep.Rows, func(r *fnCopyRow) bool {
		_, ok := fnMemoryChange(r.Changes)
		return ok && r.Result == ""
	}) {
		_, _ = fmt.Fprintln(out, fnMemoryNote)
	}
}

func fnCopyList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// runFunctionsCopySettings handles "functions copy-settings <from> --to a,b".
func runFunctionsCopySettings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "functions copy-settings"
	fset, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print the plan and results as one JSON document", stderr)
	to := fset.String("to", "", "functions to change, comma separated")
	only := fset.String("only", strings.Join(fnCopyFields, ","), "settings to copy")
	dryRun := fset.Bool("dry-run", false, "show the plan and change nothing")
	yes := fset.Bool("yes", false, "do not ask for confirmation")
	fset.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <from> --to a,b [--only timeout,concurrency,memory] [--dry-run] [--yes]\n\nRetries have no per-function setting, so they are not copied.\n\nFlags:\n", prog, label)
		fset.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fset, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	source, ok := requireOneArg(fset, stderr, prog, label, "source function name")
	if !ok {
		return exitUsage
	}
	targets := slices.DeleteFunc(fnCopyList(*to), func(n string) bool { return n == source })
	fields := fnCopyList(*only)
	unknown := slices.ContainsFunc(fields, func(f string) bool { return !slices.Contains(fnCopyFields, f) })
	if len(targets) == 0 || len(fields) == 0 || unknown {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s needs --to with other functions, and --only with %s", label, strings.Join(fnCopyFields, ", ")))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	// The client would resend a PUT on 429 or 503.
	apiclient.WithRetry(apiclient.RetryPolicy{})(client)
	ctx := context.Background()
	rep, err := fnCopyPlan(ctx, client, source, targets, fields)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	rep.DryRun = *dryRun
	pending := 0
	for _, row := range rep.Rows {
		if row.Result == "" {
			pending++
		}
	}
	apply := !*dryRun && pending > 0
	planOut := stdout
	if jsonOut {
		planOut = stderr
	}
	if !jsonOut || (apply && !*yes) {
		fnCopyPrintPlan(planOut, rep)
	}
	var stopErr error
	if apply {
		question := fmt.Sprintf("Change %d function(s)", pending)
		if err := confirmAction(os.Stdin, stderr, question, *yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		stopErr = fnCopyApply(ctx, client, rep)
	}
	if code := writeScheduledTaskResult(stdout, stderr, of, rep, func() {
		if !apply {
			return
		}
		for _, row := range rep.Rows {
			_, _ = fmt.Fprintf(stdout, "%-12s %s %s\n", row.Result, row.Function, row.Reason)
		}
	}); code != exitOK {
		return code
	}
	if stopErr != nil {
		return exitCodeForError(stopErr)
	}
	for _, row := range rep.Rows {
		if row.Result == fnCopyFailed || row.Result == fnCopySkipped {
			return exitAPIError
		}
	}
	if slices.ContainsFunc(rep.Rows, func(r *fnCopyRow) bool { return r.Result == fnCopyRefused }) {
		return exitValidation
	}
	return exitOK
}

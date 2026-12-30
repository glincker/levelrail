package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/iac"
)

func parseOnly(values []string) ([]apiclient.TimeMachineRef, error) {
	// ref: c94fab22e946
	var out []apiclient.TimeMachineRef
	for _, v := range values {
		kind, name, ok := strings.Cut(v, "/")
		if !ok || kind == "" || name == "" {
			return nil, newValidationError("--only %q must be Kind/name, such as App/web", v)
		}
		out = append(out, apiclient.TimeMachineRef{Kind: kind, Name: name})
	}
	return out, nil
}

// timeMachineNoteText says in plain words what a restore leaves out.
func timeMachineNoteText(n apiclient.TimeMachineNote) string {
	res := n.Kind + "/" + n.Name
	switch n.Code {
	case "env_missing":
		return fmt.Sprintf("%s had the variable %s then. Values are not recorded, set it again yourself.", res, n.Detail)
	case "undo_restore":
		return fmt.Sprintf("%s was deleted recently. The undo brings it back with its variables and data, stopped, then the saved settings are applied.", res)
	case "data_not_included":
		return fmt.Sprintf("%s comes back as a definition only, without its data. Restore the data from a backup.", res)
	}
	return strings.TrimSpace(res + ": " + n.Code + " " + n.Detail)
}

func printTimeMachinePlan(w io.Writer, p apiclient.TimeMachinePlan) {
	printPlan(w, p.Plan)
	printPointWarnings(w, p.Plan.Warnings)
	for _, n := range p.Notes {
		_, _ = fmt.Fprintf(w, "note: %s\n", sanitizeServerText(timeMachineNoteText(n)))
	}
	if len(p.CreatedSince) > 0 {
		names := make([]string, len(p.CreatedSince))
		for i, r := range p.CreatedSince {
			names[i] = r.Kind + "/" + r.Name
		}
		_, _ = fmt.Fprintf(w, "stays (created since, never deleted): %s\n", sanitizeServerText(strings.Join(names, ", ")))
	}
}

// restoreCommand is the command that restores id with the same choice of resources.
func restoreCommand(prog string, id int64, only []string) string {
	parts := []string{prog, "time-machine", "restore", fmt.Sprint(id)}
	for _, v := range only {
		parts = append(parts, "--only", shellWord(v))
	}
	return strings.Join(parts, " ")
}

func hashRefused(err error) bool {
	var apiErr *apiError
	return errors.As(err, &apiErr) && (apiErr.Code == iac.CodePlanStale || apiErr.Code == iac.CodePlanHashVersion)
}

// createdByRestore reports whether the restore really created something.
func createdByRestore(r iac.ApplyResult) bool {
	for _, it := range r.Results {
		if it.Status == iac.StatusApplied && it.Action == iac.ActionCreate {
			return true
		}
	}
	return false
}

func runTimeMachineRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "time-machine restore"
	fs, tokenP, apiP, profP, jsonP, outP, qP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var ref pointRef
	ref.bind(fs)
	var only stringList
	fs.Var(&only, "only", "restore only this resource, as Kind/name, repeatable")
	planOnly := fs.Bool("plan", false, "show what would change and stop")
	yes := fs.Bool("yes", false, "do not ask before writing")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, timeMachineUsage(prog)) }
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profP, jsonP, outP, qP}, prog, stderr)
	if !ok {
		return code
	}
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err)) }
	if fs.NArg() > 1 {
		return fail(newValidationError("one point at a time: %s time-machine restore <id>", prog))
	}
	refs, err := parseOnly(only)
	if err != nil {
		return fail(err)
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	id, err := ref.resolve(ctx, client, fs.Args())
	if err != nil {
		return fail(err)
	}
	ref.note(stderr)
	plan, err := client.PlanTimeMachineRestore(ctx, id, refs)
	if err != nil {
		return fail(timeMachineError(prog, err))
	}

	s := plan.Plan.Summary
	changes := s.Create + s.Update + s.Delete
	show := func() int {
		return writeResult(stdout, stderr, of, plan, func() { printTimeMachinePlan(stdout, plan) })
	}
	switch {
	case *planOnly:
		return show()
	case changes == 0 && s.Error == 0:
		if !structuredOutput {
			_, _ = fmt.Fprintf(stdout, "already matches point %d, nothing to restore\n", id)
		}
		return show()
	case changes == 0:
		if exit := show(); exit != exitOK {
			return exit
		}
		_, _ = fmt.Fprintf(stderr, "%s: nothing can be restored, fix the errors above and run: %s\n", label, restoreCommand(prog, id, only))
		return exitValidation
	}

	// Structured output is one document: the plan without --yes, else the result.
	if !structuredOutput {
		printTimeMachinePlan(stdout, plan)
	}
	if !*yes {
		if structuredOutput {
			if exit := show(); exit != exitOK {
				return exit
			}
			_, _ = fmt.Fprintf(stderr, "%s: pass --yes to restore\n", label)
			return exitValidation
		}
		if err := confirmAction(stdinSource, stderr, fmt.Sprintf("Restore %d change(s) from point %d", changes, id), false, "--yes"); err != nil {
			return fail(err)
		}
	}

	res, err := client.RestoreTimeMachine(ctx, id, refs, plan.Plan.Hash)
	if hashRefused(err) {
		return fail(fmt.Errorf("the server changed between the plan and the restore, nothing was written; run it again: %s: %w", restoreCommand(prog, id, only), err))
	}
	if err != nil {
		return fail(fmt.Errorf("%w (next: %s)", err, restoreCommand(prog, id, only)+" --plan"))
	}
	if exit := writeResult(stdout, stderr, of, res, func() {
		printApplyResult(stdout, res.ApplyResult)
		for _, u := range res.Undone {
			_, _ = fmt.Fprintf(stdout, "brought back with the undo: %s (start it if it is stopped)\n", sanitizeServerText(u.Kind+"/"+u.Name))
		}
		if res.BeforeSnapshotID > 0 {
			_, _ = fmt.Fprintf(stdout, "the state before this restore is point %d\nto go back to it: %s\n", res.BeforeSnapshotID, restoreCommand(prog, res.BeforeSnapshotID, only))
		}
		if createdByRestore(res.ApplyResult) {
			_, _ = fmt.Fprintln(stdout, "created resources stay, delete them yourself if you do not want them")
		}
	}); exit != exitOK {
		return exit
	}
	if !res.OK() {
		return iacExitError
	}
	return exitOK
}

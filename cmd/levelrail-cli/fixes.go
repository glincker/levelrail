package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	domainDefaultsFixID = "settings.domains.detected"
	suggestionParam     = "suggestion_id"
	logLimitFixID       = "docker.logs.limit"
	logLimitParamPrefix = "rotation."
	dualCopyFixID       = "apps.env.dual_copy.remove"
)

// paramFlags collects repeated --param key=value flags.
type paramFlags map[string]string

func (p paramFlags) String() string { return "" }
func (p paramFlags) Set(v string) error {
	k, val, ok := strings.Cut(v, "=")
	if !ok || k == "" {
		return fmt.Errorf("expected key=value, got %q", v)
	}
	p[k] = val
	return nil
}

// runFixes implements "fixes list|preview|apply" over /api/v1/fixes.
func runFixes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	if sub != "list" && sub != "preview" && sub != "apply" && sub != "auto" {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s fixes list [--subject S] [--all]\n  %[1]s fixes preview <id>\n  %[1]s fixes apply <id> [--param k=v] [--yes]\n  %[1]s fixes auto [list|enable <id>|enable --all [--yes]|disable <id>]\n", prog)
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "fixes "+sub, "print the result as JSON to stdout and nothing else", stderr)
	subject := fs.String("subject", "", "list: only fixes for this subject (mesh, disk, docker)")
	all := fs.Bool("all", false, "list: include fixes whose check already passes; auto enable: every safe fix that is off")
	yes := fs.Bool("yes", false, "apply, auto enable --all: skip the confirmation prompt")
	params := paramFlags{}
	fs.Var(params, "param", "apply: fix parameter as key=value (repeatable)")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	rest := fs.Args()
	if sub != "list" && sub != "auto" && len(rest) != 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("a fix id is required"))
	}
	switch sub {
	case "auto":
		return runFixesAuto(ctx, client, rest, fixesOutput{stdout: stdout, stderr: stderr, jsonOut: jsonOut, format: of, all: *all, yes: *yes})
	case "list":
		fixes, err := client.ListFixes(ctx, *subject, *all)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list fixes: %w", err))
		}
		return finishRender(stdout, stderr, of, fixes, func() { printFixes(stdout, fixes) })
	case "preview":
		f, err := client.PreviewFix(ctx, rest[0])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview fix: %w", err))
		}
		return finishRender(stdout, stderr, of, f, func() { printFixDetail(stdout, f) })
	}
	// The domain defaults, log limit and dual copy fixes apply only what was previewed.
	if !*yes || (rest[0] == domainDefaultsFixID && params[suggestionParam] == "") || rest[0] == logLimitFixID || rest[0] == dualCopyFixID {
		f, err := client.PreviewFix(ctx, rest[0])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview fix: %w", err))
		}
		if f.Param != nil && f.Param.Name == suggestionParam && params[suggestionParam] == "" {
			params[suggestionParam] = f.Param.Default
		}
		if f.ID == dualCopyFixID && f.Param != nil {
			params[f.Param.Name] = f.Param.Default
		}
		printFixDetail(stderr, f)
		if err := bindLogLimitParam(f, params); err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("%v", err))
		}
		if v := logLimitValue(f, params); v != "" {
			_, _ = fmt.Fprintf(stderr, "limits (SIZE_MB:FILES): %s\n", v)
		}
		if !*yes {
			if err := confirmFixApply(stderr); err != nil {
				return reportError(stdout, stderr, jsonOut, newValidationError("%v", err))
			}
		}
	}
	// Reaching here means --yes or an answered prompt.
	res, err := client.ApplyFixConfirmed(ctx, rest[0], params)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("apply fix: %w", err))
	}
	code := finishRender(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", res.Outcome, res.Detail)
		if res.Outcome == "fixed" {
			printAutoFixHint(ctx, client, prog, []string{rest[0]}, stderr)
		}
	})
	if code == exitOK && rest[0] == logLimitFixID && res.Outcome != "fixed" && res.Outcome != "skipped" {
		return exitCheckFailed
	}
	return code
}

// bindLogLimitParam sends "--param rotation=SIZE_MB:FILES" under the previewed plan's name,
// so the server refuses if anything shown has changed.
func bindLogLimitParam(f apiclient.Fix, params paramFlags) error {
	if f.ID != logLimitFixID || f.Param == nil || !strings.HasPrefix(f.Param.Name, logLimitParamPrefix) {
		return nil
	}
	value, given := params["rotation"]
	if !given {
		value = f.Param.Default
	}
	if value == "" || strings.HasPrefix(value, ":") || strings.HasSuffix(value, ":") {
		return fmt.Errorf("pass --param rotation=SIZE_MB:FILES to choose the log limits")
	}
	delete(params, "rotation")
	params[f.Param.Name] = value
	return nil
}

func logLimitValue(f apiclient.Fix, params paramFlags) string {
	if f.ID != logLimitFixID || f.Param == nil {
		return ""
	}
	return params[f.Param.Name]
}

func printFixes(out io.Writer, fixes []apiclient.Fix) {
	if len(fixes) == 0 {
		_, _ = fmt.Fprintln(out, "no fixes are needed right now")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tKIND\tSTATE\tRISK\tTITLE")
	for _, f := range fixes {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", f.ID, f.Kind, f.State, f.Risk, f.Title)
	}
	_ = tw.Flush()
}

func printFixDetail(out io.Writer, f apiclient.Fix) {
	check := f.Detail
	if !f.Failing {
		check = "nothing to fix"
	}
	_, _ = fmt.Fprintf(out, "%s (%s, %s)\n%s\ncheck: %s\n", f.Title, f.Kind, f.Risk, f.Why, check)
	for _, c := range f.Changes {
		_, _ = fmt.Fprintf(out, "  - %s %s\n", c.Label, c.Detail)
	}
	if f.Command != "" {
		_, _ = fmt.Fprintf(out, "run on the server:\n%s\n", f.Command)
	}
	if f.Blocked != "" {
		_, _ = fmt.Fprintln(out, f.Blocked)
	}
}

func confirmFixApply(stderr io.Writer) error {
	return confirmAction(stdinSource, stderr, "Apply this fix", false, "--yes")
}

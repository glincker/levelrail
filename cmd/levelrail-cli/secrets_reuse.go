package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	reuseCodeStepUp     = "step_up_required"
	reuseCodeStepUpCode = "step_up_code_required"
	reuseRowPlanned     = "planned"
)

// reuseReasonText explains why a copy, or a whole place, stays as it is.
var reuseReasonText = map[string]string{
	"locked":              "the secret is locked",
	"required":            "the app file marks it as required",
	"plain_copy":          "the app also sets it as a plain variable",
	"build_time":          "builds use it",
	"expiry":              "it has its own expiry date",
	"rotation_rule":       "it has its own rotation rule",
	"broker_route":        "a credential broker route uses it",
	"preview_value":       "previews have their own value for it",
	"preview_excluded":    "it is kept out of previews",
	"schedule_header":     "a scheduled request sends it",
	"pending_unclear":     "a change or rollout of the app is not finished yet",
	"not_stored":          "the value is no longer stored in the app",
	"not_allowed":         "you may not change it",
	"app_protected":       "the app is protected",
	"compose":             "a compose file manages the app",
	"no_shared_env":       "the app does not take project variables",
	"environment_has_key": "its environment already shares this name",
	"integration":         "an integration or provider also sets it",
	"outside":             "the app is outside this scope",
	"not_selected":        "not selected",
	"env_rules":           "the app's variable rules do not allow it",
	"changed":             "it changed during the run",
	"error":               "it could not be done, see the server log",
	"not_proven":          "the shared secret could not be confirmed",
	"secret_policy":       "this environment only takes secret references",
	"key_in_use":          "another app has its own value under this name",
	"shared_plain":        "the scope already has a plain variable of this name",
	"shared_other_value":  "the scope already shares another value under this name",
	"wider_scope_has_key": "an outer scope already shares this name",
	"new_app_protected":   "an app in a protected environment would receive it",
	"nothing_to_move":     "too few copies can move",
	"shared_copy":         "still has the old value",
}

func reuseReason(code string) string {
	// ref: a1ffcbfda090
	if text := reuseReasonText[code]; text != "" {
		return text
	}
	return code
}

func secretsReuseUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s secrets reuse [--project P] [flags]
  %[1]s secrets reuse share <group> --to project:<id>|environment:<id> [--yes] [flags]
  %[1]s secrets reuse replace <group> --value-stdin [--yes] [flags]

Lists secrets that hold the same value in several apps of a project. Only names
are shown.

The easiest way is the dashboard: open the project and press "Check for copies"
in the card "Used more than once". It asks for your password.
From the CLI a normal login is refused, as it is for showing a secret. Pass
--token with a token that has read:sensitive, write:sensitive and
secrets:reveal, created while signed in to the dashboard, and set
APP_SECRET_REVEAL_TOKENS=on in the server's environment. Then the CLI asks for
the password of the token's owner.

share keeps one shared secret instead of the copies. Every app keeps the value
it has, and nothing restarts. replace gives every copy one new value. Both print
the plan first; add --yes to apply it.
%[2]s`, prog, commonFlagsHelp)
}

// reuseError points a refused token to the page that does the same without one.
func reuseError(what string, err error) error {
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && isTokenRevealCode(apiErr.Code) {
		return fmt.Errorf(`%s: %w. next: in the dashboard, open the project and press "Check for copies" in the card "Used more than once"; it asks for your password`, what, err)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// reuseStepUp asks for the password once, and only when the server wants it. An authenticator code
// works a single time, so each request asks for a new one.
type reuseStepUp struct {
	stderr   io.Writer
	password string
}

// reusePrompt reads from the terminal itself, because stdin may carry the new value.
func reusePrompt(stderr io.Writer, label string) (string, error) {
	if term.IsTerminal(int(os.Stdin.Fd())) { //nolint:gosec // a terminal file descriptor always fits an int
		return promptHidden(stderr, label)
	}
	device := "/dev/tty"
	if runtime.GOOS == "windows" {
		device = "CONIN$"
	}
	tty, err := os.OpenFile(device, os.O_RDWR, 0)
	if err != nil {
		return promptHidden(stderr, label)
	}
	defer func() { _ = tty.Close() }()
	_, _ = fmt.Fprint(stderr, label)
	line, err := readHidden(int(tty.Fd())) //nolint:gosec // a terminal file descriptor always fits an int
	_, _ = fmt.Fprintln(stderr)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", strings.TrimSuffix(label, ": "), err)
	}
	return string(line), nil
}

func reuseCall[T any](s *reuseStepUp, call func(*apiclient.StepUpProof) (T, error)) (T, error) {
	proof := func() *apiclient.StepUpProof {
		if s.password == "" {
			return nil
		}
		return &apiclient.StepUpProof{Password: s.password}
	}
	out, err := call(proof())
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.Code == reuseCodeStepUp && s.password == "" {
		if s.password, err = reusePrompt(s.stderr, "Password: "); err != nil {
			return out, err
		}
		out, err = call(proof())
	}
	if errors.As(err, &apiErr) && apiErr.Code == reuseCodeStepUpCode {
		code, perr := reusePrompt(s.stderr, "Authenticator code: ")
		if perr != nil {
			return out, perr
		}
		withCode := proof()
		if withCode == nil {
			return out, err
		}
		withCode.Code = strings.TrimSpace(code)
		out, err = call(withCode)
	}
	return out, err
}

func runSecretsReuse(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "help":
			_, _ = fmt.Fprint(stdout, secretsReuseUsage(prog))
			return exitOK
		case "share":
			return runSecretsReuseShare(prog, args[1:], stdout, stderr, lookupEnv)
		case "replace":
			return runSecretsReuseReplace(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets reuse", "print the groups as JSON to stdout and nothing else", stderr)
	project := fs.String("project", "", "compare one project only, by id or name")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, secretsReuseUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: unknown secrets reuse subcommand %q\n\n%s", prog, fs.Arg(0), secretsReuseUsage(prog))
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	list, err := reuseCall(&reuseStepUp{stderr: stderr}, func(p *apiclient.StepUpProof) (apiclient.SecretReuseList, error) {
		return client.FindSecretReuse(context.Background(), apiclient.SecretReuseFindRequest{Project: *project, StepUp: p})
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, reuseError("find reused secrets", err))
	}
	if rerr := renderResult(stdout, of.Format, of.Query, list, func() { printReuseList(stdout, prog, list) }); rerr != nil {
		_, _ = fmt.Fprintln(stderr, rerr)
		return exitCodeForError(rerr)
	}
	return exitOK
}

func printReuseList(w io.Writer, prog string, list apiclient.SecretReuseList) {
	if len(list.Groups) == 0 {
		_, _ = fmt.Fprintf(w, "No reused secrets found. Values shorter than %d characters are not compared.\n", list.MinLength)
		return
	}
	for _, g := range list.Groups {
		where := "apps outside a project"
		if g.Project != "" {
			where = "apps of " + g.Project
		}
		_, _ = fmt.Fprintf(w, "%s\n  %s: the same value in %d %s\n", g.ID, strings.Join(g.Keys, ", "), g.AppCount, where)
		for _, c := range g.Copies {
			_, _ = fmt.Fprintf(w, "    %s %s\n", c.App, c.Key)
		}
		for _, p := range g.Places {
			if p.Blocked == "" {
				_, _ = fmt.Fprintf(w, "  fix: %s secrets reuse share %s --to %s:%s%s\n", prog, g.ID, p.Kind, p.ID, reuseKeyFlag(g, p.Key))
				break
			}
			_, _ = fmt.Fprintf(w, "  not shareable in %s %s: %s%s\n", p.Kind, p.Name, reuseReason(p.Blocked), reuseAppList(p.BlockedBy))
		}
	}
}

func reuseKeyFlag(g apiclient.SecretReuseGroup, key string) string {
	if len(g.Keys) < 2 {
		return ""
	}
	return " --key " + key
}

func reuseAppList(apps []string) string {
	if len(apps) == 0 {
		return ""
	}
	return " (" + strings.Join(apps, ", ") + ")"
}

func parseReuseTarget(s string) (apiclient.SecretReuseTarget, error) {
	kind, id, ok := strings.Cut(s, ":")
	if !ok || id == "" || (kind != "project" && kind != "environment") {
		return apiclient.SecretReuseTarget{}, newValidationError("--to must be project:<id> or environment:<id>")
	}
	return apiclient.SecretReuseTarget{Kind: kind, ID: id}, nil
}

func splitReuseApps(s string) []string {
	var out []string
	for _, app := range strings.Split(s, ",") {
		if app = strings.TrimSpace(app); app != "" {
			out = append(out, app)
		}
	}
	return out
}

// printReuseSharedCopies tells how to change the shared secrets a replace does not reach.
func printReuseSharedCopies(w io.Writer, prog string, rows []apiclient.SecretReuseRow) {
	for _, row := range rows {
		if row.Shared != nil {
			_, _ = fmt.Fprintf(w, "The shared secret %s of %s %s keeps the old value. Change it too: %s shared-env rotate --scope %s --id %s %s --value-file -\n",
				row.Key, row.Shared.Kind, row.SharedName, prog, row.Shared.Kind, row.Shared.ID, row.Key)
		}
	}
}

func printReuseRows(w io.Writer, rows []apiclient.SecretReuseRow) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	for _, row := range rows {
		note, name := "", row.App
		if row.Shared != nil {
			name = row.Shared.Kind + " " + row.SharedName
		}
		if row.Reason != "" {
			note = reuseReason(row.Reason)
		} else if row.NeedsApproval {
			note = "protected environment: saved only, the app starts with the old value until its release"
		}
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", name, row.Key, row.Status, note)
	}
	_ = tw.Flush()
}

// reuseRowsDone reports whether every planned row got its result.
func reuseRowsDone(plan, result []apiclient.SecretReuseRow, want string) bool {
	planned, done := 0, 0
	for _, row := range plan {
		if row.Status == reuseRowPlanned {
			planned++
		}
	}
	for _, row := range result {
		if row.Status == want {
			done++
		}
	}
	return done >= planned
}

func runSecretsReuseShare(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets reuse share", "print the plan or the result as JSON to stdout and nothing else", stderr)
	to := fs.String("to", "", "where to keep the one shared secret: project:<id> or environment:<id>")
	project := fs.String("project", "", "compare one project only, by id or name")
	key := fs.String("key", "", "the name to share, when the group has several")
	apps := fs.String("apps", "", "move only these apps, comma separated")
	allowNew := fs.Bool("allow-new-apps", false, "confirm that the listed apps without this secret receive it")
	yes := fs.Bool("yes", false, "apply the plan")
	group, of, conn, code, ok := parseReuseFix(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, "secrets reuse share", stderr)
	if !ok {
		return code
	}
	target, err := parseReuseTarget(*to)
	if err != nil {
		return reportError(stdout, stderr, conn.json, err)
	}
	client := apiClientFromFlags(prog, conn.apiURL, conn.token, conn.profile, lookupEnv)
	req := apiclient.SecretReuseShareRequest{Group: group, Project: reuseProjectArg(*project, target), To: target, Key: *key, Apps: splitReuseApps(*apps), AllowNewApps: *allowNew}
	send := &reuseStepUp{stderr: stderr}
	run := func(dry bool) (apiclient.SecretReuseShareResult, error) {
		return reuseCall(send, func(p *apiclient.StepUpProof) (apiclient.SecretReuseShareResult, error) {
			req.DryRun, req.StepUp = &dry, p
			return client.ShareReusedSecret(context.Background(), req)
		})
	}
	plan, err := run(true)
	if err != nil {
		return reportError(stdout, stderr, conn.json, reuseError("plan the shared secret", err))
	}
	place := plan.Place
	needsConfirm := len(place.NewApps) > 0 && !*allowNew
	if !*yes || place.Blocked != "" || needsConfirm {
		if rerr := renderResult(stdout, of.Format, of.Query, plan, func() {
			_, _ = fmt.Fprintf(stdout, "%s as one shared secret of %s %s\n", place.Key, place.Kind, place.Name)
			printReuseRows(stdout, place.Rows)
			if len(place.NewApps) > 0 {
				_, _ = fmt.Fprintf(stdout, "Would newly receive it: %s. Confirm with --allow-new-apps.\n", strings.Join(place.NewApps, ", "))
			}
			if place.Blocked == "" && !place.Exists {
				_, _ = fmt.Fprintln(stdout, "Later previews that take over the variables of these apps receive it too.")
			}
			switch {
			case place.Blocked != "":
				_, _ = fmt.Fprintf(stdout, "Not possible: %s%s\n", reuseReason(place.Blocked), reuseAppList(place.BlockedBy))
			case !*yes:
				_, _ = fmt.Fprintln(stdout, "Nothing changed. Add --yes to apply.")
			}
		}); rerr != nil {
			_, _ = fmt.Fprintln(stderr, rerr)
			return exitCodeForError(rerr)
		}
		if *yes || place.Blocked != "" {
			return exitCheckFailed
		}
		return exitOK
	}
	req.PlanHash = plan.PlanHash
	res, err := run(false)
	if err != nil {
		return reportError(stdout, stderr, conn.json, reuseError("share the secret", err))
	}
	if rerr := renderResult(stdout, of.Format, of.Query, res, func() {
		printReuseRows(stdout, res.Place.Rows)
		if res.Place.Exists {
			_, _ = fmt.Fprintf(stdout, "%s is now a shared secret of %s %s. No app was restarted.\n", place.Key, place.Kind, place.Name)
		} else {
			_, _ = fmt.Fprintln(stdout, "No copy was moved, so no shared secret was kept.")
		}
	}); rerr != nil {
		_, _ = fmt.Fprintln(stderr, rerr)
		return exitCodeForError(rerr)
	}
	if !reuseRowsDone(place.Rows, res.Place.Rows, "moved") {
		return exitCheckFailed
	}
	return exitOK
}

// reuseProjectArg narrows the comparison to the target project when no project was named.
func reuseProjectArg(project string, t apiclient.SecretReuseTarget) string {
	if project == "" && t.Kind == "project" {
		return t.ID
	}
	return project
}

func runSecretsReuseReplace(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets reuse replace", "print the plan or the result as JSON to stdout and nothing else", stderr)
	project := fs.String("project", "", "compare one project only, by id or name")
	apps := fs.String("apps", "", "replace only in these apps, comma separated")
	fromStdin := fs.Bool("value-stdin", false, "read the new value from stdin")
	yes := fs.Bool("yes", false, "apply the plan")
	group, of, conn, code, ok := parseReuseFix(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, "secrets reuse replace", stderr)
	if !ok {
		return code
	}
	var value string
	if *yes {
		if !*fromStdin {
			return reportError(stdout, stderr, conn.json, newValidationError("--value-stdin is required with --yes, a value on the command line would stay in the shell history"))
		}
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			return reportError(stdout, stderr, conn.json, fmt.Errorf("read the new value: %w", err))
		}
		if value = strings.TrimRight(string(raw), "\r\n"); value == "" {
			return reportError(stdout, stderr, conn.json, newValidationError("the new value on stdin is empty"))
		}
	}
	client := apiClientFromFlags(prog, conn.apiURL, conn.token, conn.profile, lookupEnv)
	req := apiclient.SecretReuseReplaceRequest{Group: group, Project: *project, Apps: splitReuseApps(*apps)}
	send := &reuseStepUp{stderr: stderr}
	run := func(dry bool) (apiclient.SecretReuseReplaceResult, error) {
		return reuseCall(send, func(p *apiclient.StepUpProof) (apiclient.SecretReuseReplaceResult, error) {
			req.DryRun, req.StepUp = &dry, p
			return client.ReplaceReusedSecret(context.Background(), req)
		})
	}
	res, err := run(true)
	if err != nil {
		return reportError(stdout, stderr, conn.json, reuseError("plan the new value", err))
	}
	planned := res.Rows
	if *yes {
		req.PlanHash, req.Value = res.PlanHash, value
		if res, err = run(false); err != nil {
			return reportError(stdout, stderr, conn.json, reuseError("replace the value", err))
		}
	}
	if rerr := renderResult(stdout, of.Format, of.Query, res, func() {
		printReuseRows(stdout, res.Rows)
		printReuseSharedCopies(stdout, prog, res.Rows)
		if *yes {
			_, _ = fmt.Fprintln(stdout, "Saved. Restart the apps to use the new value. The old one stays sealed with each app's last release until its next release.")
		} else {
			_, _ = fmt.Fprintln(stdout, "Nothing changed. Add --yes to apply.")
		}
	}); rerr != nil {
		_, _ = fmt.Fprintln(stderr, rerr)
		return exitCodeForError(rerr)
	}
	if *yes && !reuseRowsDone(planned, res.Rows, "replaced") {
		return exitCheckFailed
	}
	return exitOK
}

type reuseConn struct {
	token, apiURL, profile string
	json                   bool
}

// parseReuseFix parses the flags both fixes share and takes the group id.
func parseReuseFix(fs *flag.FlagSet, args []string, ptrs apiFlagPtrs, prog, name string, stderr io.Writer) (group string, of outputFlags, conn reuseConn, code int, ok bool) {
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, secretsReuseUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, ptrs, prog, stderr)
	if !ok {
		return "", of, conn, exitCode, false
	}
	rest, ok := requireArgs(fs, stderr, prog, name, "a group id from \"secrets reuse\"", 1)
	if !ok {
		return "", of, conn, exitUsage, false
	}
	return rest[0], of, reuseConn{token: tokenFlag, apiURL: apiURLFlag, profile: profileFlag, json: jsonOut}, exitOK, true
}

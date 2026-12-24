package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

type cliContext struct {
	ctx     context.Context
	stdout  io.Writer
	stderr  io.Writer
	jsonOut bool
	client  *Client
	force   bool // plain writes may drop a key apps still inherit
}

// Scoped variables are inherited by every app under the scope, not copied into each app's env.
func runSharedEnv(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, sharedEnvUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, sharedEnvUsage(prog))
		return exitOK
	case "list":
		return runSharedEnvList(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runSharedEnvSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete":
		return runSharedEnvDelete(prog, args[1:], stdout, stderr, lookupEnv)
	case "usage":
		return runSharedEnvUsage(prog, args[1:], stdout, stderr, lookupEnv)
	case "rotate":
		return runSharedEnvRotate(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown shared-env subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, sharedEnvUsage(prog))
		return exitUsage
	}
}

func sharedEnvUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s shared-env list   --scope SCOPE --id ID [flags]                     list shared vars, plain and secret-marked alike
  %[1]s shared-env set    --scope SCOPE --id ID <key> <value> [--secret] [--apply]    set (or replace) one shared var
  %[1]s shared-env delete --scope SCOPE --id ID <key> [--secret] [--force] [--apply]  remove one shared var
  %[1]s shared-env usage  --scope SCOPE --id ID [key]                       show which apps inherit each shared var
  %[1]s shared-env rotate --scope SCOPE --id ID <key> [--value-file PATH|-]  rotate a secret shared var and restart its apps one at a time

SCOPE is one of: project, organization, environment.

A plain shared var's value is stored as-is; --secret encrypts it the
same way an app's own { secret: true } env vars are (internal/secrets),
and its value is never shown again, only its key.

Run "%[1]s shared-env <subcommand> -h" for a subcommand's own flags.
`, prog)
}

// sharedEnvScopeFlags adds --scope/--id to fs, shared by all three
// subcommands below.
func sharedEnvScopeFlags(fs *flag.FlagSet) (scope, id *string) {
	scope = fs.String("scope", "", "shared var scope: project, organization, or environment (required)")
	id = fs.String("id", "", "the scope's resource id (required)")
	return scope, id
}

func validateSharedEnvScope(stdout, stderr io.Writer, jsonOut bool, scope, id string) (int, bool) {
	switch scope {
	case "project", "organization", "environment":
	default:
		return reportError(stdout, stderr, jsonOut, newValidationError("--scope must be one of: project, organization, environment")), false
	}
	if id == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--id is required")), false
	}
	return exitOK, true
}

func runSharedEnvList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "shared-env list", "print shared vars as JSON to stdout and nothing else", stderr)
	scopeP, idP := sharedEnvScopeFlags(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, sharedEnvListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if code, ok := validateSharedEnvScope(stdout, stderr, jsonOut, *scopeP, *idP); !ok {
		return code
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	vars, err := client.ListSharedEnvAll(context.Background(), *scopeP, *idP)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list shared env vars for %s %q: %w", *scopeP, *idP, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, vars, func() { printSharedEnvVarsTable(stdout, vars) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printSharedEnvVarsTable(out io.Writer, vars []sharedEnvVarResource) {
	if len(vars) == 0 {
		_, _ = fmt.Fprintln(out, "no shared vars set")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KEY\tVALUE\tSECRET\tAGE\tSTALE")
	for _, v := range vars {
		value := v.Value
		if v.Secret {
			value = "(hidden)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\t%s\t%t\n", v.Key, value, v.Secret, formatSecretAge(v.UpdatedAt), v.Stale)
	}
	_ = tw.Flush()
}

func sharedEnvListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s shared-env list --scope SCOPE --id ID [flags]

Lists every shared var at the given scope, plain and secret-marked
alike. A secret-marked entry's value is never shown.

Flags:
  --scope string          project, organization, or environment (required)
  --id string              the scope's resource id (required)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print shared vars as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runSharedEnvSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, _, _ := apiFlagSet(prog, "shared-env set", "unused for this subcommand", stderr)
	scopeP, idP := sharedEnvScopeFlags(fs)
	var secret bool
	fs.BoolVar(&secret, "secret", false, "encrypt the value (internal/secrets), never shown again")
	applyFlags := bindSharedApplyFlags(fs)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s shared-env set --scope SCOPE --id ID <key> <value> [--secret] [--apply] [--yes] [flags]\n\nSets (or replaces) one shared var's value. With --apply the apps that inherit it restart one at a time.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP

	if code, ok := validateSharedEnvScope(stdout, stderr, jsonOut, *scopeP, *idP); !ok {
		return code
	}
	rest, ok := requireArgs(fs, stderr, prog, "shared-env set", "a key and a value", 2)
	if !ok {
		return exitUsage
	}
	key, value := rest[0], rest[1]

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	c := cliContext{ctx: ctx, stdout: stdout, stderr: stderr, jsonOut: jsonOut, client: client}
	change := sharedEnvChange{c: c, prog: prog, scope: *scopeP, id: *idP, key: key, secret: secret, value: value,
		write: func(c cliContext) int {
			return applySharedEnvKey(c, *scopeP, *idP, key, "set", "set", secret,
				func() error { return client.SetSharedEnvSecret(ctx, *scopeP, *idP, key, value) },
				func(current map[string]string) { current[key] = value },
			)
		}}
	return change.finish(applyFlags, lookupEnv)
}

func runSharedEnvDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, _, _ := apiFlagSet(prog, "shared-env delete", "unused for this subcommand", stderr)
	scopeP, idP := sharedEnvScopeFlags(fs)
	var secret, force bool
	fs.BoolVar(&secret, "secret", false, "the key is secret-marked, not a plain var")
	fs.BoolVar(&force, "force", false, "remove the key even when apps still inherit it")
	applyFlags := bindSharedApplyFlags(fs)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s shared-env delete --scope SCOPE --id ID <key> [--secret] [--force] [--apply] [--yes] [flags]\n\nRemoves one shared var. A var apps still inherit is refused without --force. With --apply those apps restart one at a time.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP

	if code, ok := validateSharedEnvScope(stdout, stderr, jsonOut, *scopeP, *idP); !ok {
		return code
	}
	key, ok := requireOneArg(fs, stderr, prog, "shared-env delete", "key")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	c := cliContext{ctx: ctx, stdout: stdout, stderr: stderr, jsonOut: jsonOut, client: client, force: force}
	change := sharedEnvChange{c: c, prog: prog, scope: *scopeP, id: *idP, key: key, secret: secret, remove: true,
		write: func(c cliContext) int {
			return applySharedEnvKey(c, *scopeP, *idP, key, "delete", "removed", secret,
				func() error {
					if force {
						return client.ForceDeleteSharedEnvSecret(ctx, *scopeP, *idP, key)
					}
					return client.DeleteSharedEnvSecret(ctx, *scopeP, *idP, key)
				},
				func(current map[string]string) { delete(current, key) },
			)
		}}
	return change.finish(applyFlags, lookupEnv)
}

// Secret values use the encrypted single-key route; plain values use a read-merge-write.
func applySharedEnvKey(c cliContext, scope, id, key, errVerb, resultVerb string, secret bool, secretOp func() error, mutate func(map[string]string)) int {
	if secret {
		if err := secretOp(); err != nil {
			return reportError(c.stdout, c.stderr, c.jsonOut, fmt.Errorf("%s secret shared var %q for %s %q: %w", errVerb, key, scope, id, err))
		}
		_, _ = fmt.Fprintf(c.stdout, "secret shared var %q %s for %s %q\n", key, resultVerb, scope, id)
		return exitOK
	}

	current, err := getPlainSharedEnv(c.ctx, c.client, scope, id)
	if err != nil {
		return reportError(c.stdout, c.stderr, c.jsonOut, fmt.Errorf("read current shared vars for %s %q: %w", scope, id, err))
	}
	mutate(current)
	write := setPlainSharedEnv
	if c.force {
		write = func(ctx context.Context, client *Client, scope, id string, vars map[string]string) error {
			_, err := client.ForceSetSharedEnv(ctx, scope, id, vars)
			return err
		}
	}
	if err := write(c.ctx, c.client, scope, id, current); err != nil {
		return reportError(c.stdout, c.stderr, c.jsonOut, fmt.Errorf("%s shared var %q for %s %q: %w", errVerb, key, scope, id, err))
	}
	_, _ = fmt.Fprintf(c.stdout, "shared var %q %s for %s %q\n", key, resultVerb, scope, id)
	return exitOK
}

func getPlainSharedEnv(ctx context.Context, client *Client, scope, id string) (map[string]string, error) {
	switch scope {
	case "project":
		return client.GetProjectEnv(ctx, id)
	case "organization":
		return client.GetOrganizationEnv(ctx, id)
	default:
		return client.GetEnvironmentEnv(ctx, id)
	}
}

// setScopeEnv is the full replace behind the env-set commands.
func setScopeEnv(ctx context.Context, client *Client, scope, id string, vars map[string]string, force bool) (map[string]string, error) {
	switch {
	case force:
		return client.ForceSetSharedEnv(ctx, scope, id, vars)
	case scope == "project":
		return client.SetProjectEnv(ctx, id, vars)
	case scope == "organization":
		return client.SetOrganizationEnv(ctx, id, vars)
	default:
		return client.SetEnvironmentEnv(ctx, id, vars)
	}
}

func setPlainSharedEnv(ctx context.Context, client *Client, scope, id string, vars map[string]string) error {
	var err error
	switch scope {
	case "project":
		_, err = client.SetProjectEnv(ctx, id, vars)
	case "organization":
		_, err = client.SetOrganizationEnv(ctx, id, vars)
	default:
		_, err = client.SetEnvironmentEnv(ctx, id, vars)
	}
	return err
}

// Rotating a repeat call after a failed restart restarts only the apps that did not finish.
func runSharedEnvRotate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, _, _ := apiFlagSet(prog, "shared-env rotate", "unused for this subcommand", stderr)
	scopeP, idP := sharedEnvScopeFlags(fs)
	value := fs.String("value", "", "the new value (default: a generated one). Prefer --value-file, which keeps it out of shell history")
	valueFile := fs.String("value-file", "", `file holding the new value, or "-" for stdin`)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s shared-env rotate --scope SCOPE --id ID <key> [--value-file PATH|- | --value V] [flags]\n\nRotates a secret shared var and restarts the apps that inherit it, one at a time.\nWithout a value the server generates a random one: do not do that for a key another company issued.\nAfter a failed restart, run it again to restart only the apps that did not finish. Another value is refused until then.\nProtected apps keep running on the old value until they are unprotected.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if code, ok := validateSharedEnvScope(stdout, stderr, *jsonOutP, *scopeP, *idP); !ok {
		return code
	}
	key, ok := requireOneArg(fs, stderr, prog, "shared-env rotate", "key")
	if !ok {
		return exitUsage
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["value"] && given["value-file"] {
		return reportError(stdout, stderr, *jsonOutP, newValidationError("use either --value-file or --value, not both"))
	}
	// Checked by presence: an empty path (an unset shell variable) must not turn into a generated value.
	if given["value-file"] {
		v, err := readNewSecretValue(*valueFile, stderr)
		if err != nil {
			return reportError(stdout, stderr, *jsonOutP, err)
		}
		*value = v
	}
	client := apiClientFromFlags(prog, *apiURLFlagP, *tokenFlagP, *profileFlagP, lookupEnv)
	res, err := client.RotateSharedEnvSecret(context.Background(), *scopeP, *idP, key, *value)
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, fmt.Errorf("rotate shared var %q for %s %q: %w", key, *scopeP, *idP, err))
	}
	if res.RestartsOnly {
		_, _ = fmt.Fprintf(stdout, "finished the restarts of the last rotation of %q for %s %q, no new value was written\n", key, *scopeP, *idP)
	} else {
		_, _ = fmt.Fprintf(stdout, "secret shared var %q rotated for %s %q\n", key, *scopeP, *idP)
	}
	if res.Note != "" {
		_, _ = fmt.Fprintf(stdout, "%s\n", sanitizeServerText(res.Note))
	}
	return exitOK
}

func runSharedEnvUsage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "shared-env usage", "print usage as JSON to stdout and nothing else", stderr)
	scopeP, idP := sharedEnvScopeFlags(fs)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s shared-env usage --scope SCOPE --id ID [key] [flags]\n\nShows which apps inherit each shared var. Apps you cannot read are only counted.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, reorderArgsFlagsFirst(fs, args), apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if code, ok := validateSharedEnvScope(stdout, stderr, jsonOut, *scopeP, *idP); !ok {
		return code
	}
	if fs.NArg() > 1 {
		_, _ = fmt.Fprintf(stderr, "%s: shared-env usage takes at most one key\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	usage, err := client.SharedEnvUsage(context.Background(), *scopeP, *idP, fs.Arg(0))
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("shared var usage for %s %q: %w", *scopeP, *idP, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, usage, func() { printSharedEnvUsageTable(stdout, usage) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printSharedEnvUsageTable(out io.Writer, usage []apiclient.SharedEnvKeyUsage) {
	if len(usage) == 0 {
		_, _ = fmt.Fprintln(out, "no shared vars set")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KEY\tAPPS\tHIDDEN\tUSED BY")
	for _, u := range usage {
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%s\n", u.Key, len(u.Apps)+u.HiddenApps, u.HiddenApps, strings.Join(u.Apps, ", "))
	}
	_ = tw.Flush()
}

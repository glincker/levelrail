package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsEnv(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsEnvUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsEnvUsage(prog))
		return exitOK
	case "apply":
		return runEnvApply(prog, args[1:], stdout, stderr, lookupEnv)
	case "import":
		return runAppsEnvImport(prog, args[1:], stdout, stderr, lookupEnv)
	case "export":
		return runAppsEnvExport(prog, args[1:], stdout, stderr, lookupEnv)
	case "list":
		return runAppsEnvList(prog, args[1:], stdout, stderr, lookupEnv)
	case "edit":
		return runAppsEnvEdit(prog, args[1:], stdout, stderr, lookupEnv)
	case "note":
		return runAppsEnvNote(prog, args[1:], stdout, stderr, lookupEnv)
	case "get":
		return runAppsEnvGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "pull":
		return runEnvPull(prog, args[1:], stdout, stderr, lookupEnv)
	case "push":
		return runEnvPush(prog, args[1:], stdout, stderr, lookupEnv)
	case "diff":
		return runAppsEnvDiff(prog, args[1:], stdout, stderr, lookupEnv)
	case "scan-code":
		return runAppsEnvScanCode(prog, args[1:], stdout, stderr, lookupEnv)
	case "refs":
		return runAppsEnvRefs(prog, args[1:], stdout, stderr, lookupEnv)
	case "check":
		return runAppsEnvCheck(prog, args[1:], stdout, stderr, lookupEnv)
	case "convert-to-secret":
		return runAppsEnvConvertToSecret(prog, args[1:], stdout, stderr, lookupEnv)
	case "rename":
		return runAppsEnvRename(prog, args[1:], stdout, stderr, lookupEnv)
	case "contract":
		return runAppsEnvContract(prog, args[1:], stdout, stderr, lookupEnv)
	case "history":
		return runAppsEnvHistory(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps env subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsEnvUsage(prog))
		return exitUsage
	}
}

func appsEnvUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps env import <name> --file .env [--dry-run] [--keep-existing] [--all-secrets|--all-plain] [--secret-pattern GLOBS] [flags]   merge a .env file: sensitive keys to secrets, the rest to plain env
  %[1]s apps env export <name> [--out FILE] [--reveal] [--format dotenv|json]      write an app's env vars as .env text
  %[1]s apps env list <name> [flags]                                              list variable names, types and notes, never values
  %[1]s apps env note <name> <KEY> <text> [flags]                                 say what a variable is and where to get it
  %[1]s apps env get <name> <KEY> [--reveal] [flags]                              print one variable
  %[1]s apps env edit <name> [--yes] [--apply|--no-apply] [flags]                 edit plain variables in your editor, review, then save
  %[1]s apps env convert-to-secret <name> <KEY> [flags]                           move a plain variable into the secret store
  %[1]s apps env rename <name> <OLD> <NEW> [--overwrite-locked] [flags]           rename a variable or secret and keep its value
  %[1]s apps env diff <app-a> <app-b> [flags]                                     compare two apps' env vars (secrets by key only)
  %[1]s apps env check <name> [--fix] [flags]                                     find empty, shadowed, duplicate and missing variables
  %[1]s apps env scan-code <name> [flags]                                         compare the variables the code reads with the ones the app has
  %[1]s apps env refs <name> [--set KEY=app.url] [flags]                          point a variable at another app's address
  %[1]s apps env history <name> [--limit N] [flags]                               list who added, changed or removed which variable
  %[1]s apps env contract show|set|check <name> [flags]                           declare required keys; check exits 1 when they are not met

Sensitive and secret values are masked unless --reveal is given. --reveal
asks for your password (and authenticator code) at the prompt, needs a token
with read:sensitive and secrets:reveal, and is audited. Import sends keys
that look sensitive (*_KEY, *_SECRET, *_TOKEN, *PASSWORD*, DATABASE_URL and
similar) to the secret store and the rest to plain env. A key that is already
a secret is skipped, and a masked value in the file keeps the stored one.

Examples:
  %[1]s apps env list web
  %[1]s apps env import web --file .env --dry-run
  %[1]s apps env get web LOG_LEVEL

Run "%[1]s apps env <subcommand> -h" for a subcommand's own flags.
`, prog)
}

// appSecretKeys returns the union of the app's declared secret env names
// and the keys held in its secret store.
func appSecretKeys(ctx context.Context, client *Client, name string, declared []string) ([]string, error) {
	stored, err := client.ListSecrets(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("list secrets for app %q: %w", name, err)
	}
	seen := map[string]bool{}
	var out []string
	for _, k := range declared {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, s := range stored {
		if !seen[s.Key] {
			seen[s.Key] = true
			out = append(out, s.Key)
		}
	}
	return out, nil
}

type envImportResult struct {
	App     string `json:"app"`
	DryRun  bool   `json:"dry_run"`
	Applied bool   `json:"applied"`
	// Saved is true once the change is stored; Pending means it still waits for a restart.
	Saved   bool `json:"saved,omitempty"`
	Pending bool `json:"pending,omitempty"`
	// SecretsSet counts keys written to the secret store.
	SecretsSet int           `json:"secrets_set"`
	Plan       envImportPlan `json:"plan"`
	// EnvReport lists accepted keys, rejected lines with reasons and warnings; never a value.
	EnvReport *envImportReport `json:"env_report,omitempty"`
}

func runAppsEnvImport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env import", "print the import plan as JSON to stdout and nothing else", stderr)
	var file string
	var dryRun, keepExisting, apply, noApply, allSecrets, allPlain, strict bool
	fs.BoolVar(&strict, "strict", false, "exit non-zero and import nothing when any line or key is rejected (default: import the valid keys)")
	var secretPatterns string
	fs.BoolVar(&allSecrets, "all-secrets", false, "send every imported key to the secret store")
	fs.BoolVar(&allPlain, "all-plain", false, "send every imported key to plain env, even ones that look sensitive")
	fs.StringVar(&secretPatterns, "secret-pattern", "", "comma-separated key globs (for example STRIPE_*,*_DSN) that also go to the secret store")
	fs.BoolVar(&apply, "apply", false, "restart the app now so the new env reaches the running container")
	fs.BoolVar(&noApply, "no-apply", false, "leave the change pending even when apps.env_apply_on_set is on")
	fs.StringVar(&file, "file", "", "path to the .env file to import (required)")
	fs.BoolVar(&dryRun, "dry-run", false, "show what would change without saving")
	fs.BoolVar(&keepExisting, "keep-existing", false, "leave keys that already exist with a different value untouched")
	retry := bindEnvRetryFlags(fs, lookupEnv)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps env import <name> --file .env [flags]\n\nMerges a .env file into the app. Keys that look sensitive go to the secret\nstore and the rest to plain env; --all-secrets and --all-plain override that, and --secret-pattern GLOBS adds key globs to the secret store.\nKeys already set as secrets are skipped. Only key names are printed. Env changes take effect on the next restart,\nor now with --apply.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps env import", "app name")
	if !ok {
		return exitUsage
	}
	if file == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("apps env import requires --file"))
	}
	if envApplyConflict(stderr, prog, apply, noApply) {
		return exitUsage
	}
	if allSecrets && allPlain {
		return reportError(stdout, stderr, jsonOut, newValidationError("--all-secrets and --all-plain cannot be combined"))
	}
	if allPlain && secretPatterns != "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--secret-pattern cannot be combined with --all-plain"))
	}
	mode := envRouteAuto
	switch {
	case allSecrets:
		mode = envRouteAllSecrets
	case allPlain:
		mode = envRouteAllPlain
	}
	data, err := os.ReadFile(file) //nolint:gosec // operator-supplied local path, same trust boundary as every other --file flag in this CLI
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("read env file %q: %v", file, err))
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get app %q: %w", name, err))
	}
	secretKeys, err := appSecretKeys(ctx, client, name, app.SecretEnv)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	if bound, err := client.ListBoundEnv(ctx, name); err == nil {
		for _, b := range bound {
			secretKeys = append(secretKeys, b.Key)
		}
	}

	scanned, report := scanEnvFile(data)
	if len(report.Accepted) == 0 && len(report.Rejected) > 0 || strict && len(report.Rejected) > 0 {
		failed := envImportResult{App: name, DryRun: dryRun, EnvReport: &report}
		_ = writeResult(stdout, stderr, of, failed, func() { printEnvImportReport(stdout, report) })
		_, _ = fmt.Fprintf(stderr, "%s: nothing was imported, %d line(s) or key(s) were rejected (see the report above)\n", prog, len(report.Rejected))
		return exitValidation
	}
	plainEntries, secretEntries := routeEnvImport(scanned, secretKeys, mode, splitCSV(secretPatterns))
	plan := planEnvImport(app.Env, plainEntries, secretKeys, keepExisting)
	for _, e := range secretEntries {
		plan.ToSecret = append(plan.ToSecret, e.Key)
		// A plain copy would shadow the secret, so the move drops it from env.
		if _, ok := plan.Merged[e.Key]; ok {
			delete(plan.Merged, e.Key)
			plan.movedFromEnv = true
		}
	}
	result := envImportResult{App: name, DryRun: dryRun, Plan: plan, EnvReport: &report}
	warnEnvSecrets(ctx, client, stderr, name, plan)

	willChange := len(plan.New) > 0 || (len(plan.Changed) > 0 && !keepExisting) || plan.movedFromEnv
	if !dryRun && willChange {
		var moved []string
		for _, e := range secretEntries {
			if _, ok := app.Env[e.Key]; ok {
				moved = append(moved, e.Key)
			}
		}
		if _, err := mergeEnv(ctx, client, prog, name, app, *retry, envMergeFromPlan(plan, keepExisting, moved)); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		result.Applied = true
	}
	var failed []string
	if !dryRun {
		ver := &envVersionTracker{}
		for _, e := range secretEntries {
			if _, err := setSecretMaybeBuildTime(client, prog, name, e.Key, e.Value, false, false, ver, *retry); err != nil {
				_, _ = fmt.Fprintf(stderr, "secret %q for app %q: %v\n", e.Key, name, err)
				failed = append(failed, e.Key)
				continue
			}
			result.Applied = true
		}
		result.SecretsSet = len(secretEntries) - len(failed)
	}

	code := writeResult(stdout, stderr, of, result, func() { printEnvImportHuman(stdout, name, result) })
	if result.Applied {
		hintOut := stdout
		if of.Format == outputJSON || of.Query != "" {
			hintOut = io.Discard
		}
		doApply, reason := resolveEnvApply(ctx, client, apply, noApply)
		if applyCode := afterConfigWriteReason(ctx, client, prog, name, doApply, reason, hintOut, stderr); code == exitOK {
			code = applyCode
		}
	}
	if len(failed) > 0 {
		_, _ = fmt.Fprintf(stderr, "%d of %d secret(s) failed: %s\n", len(failed), len(secretEntries), strings.Join(failed, ", "))
		if code == exitOK {
			code = exitAPIError
		}
	}
	return code
}

func printEnvImportHuman(w io.Writer, name string, r envImportResult) {
	if r.EnvReport != nil && (len(r.EnvReport.Rejected) > 0 || len(r.EnvReport.Warnings) > 0) {
		printEnvImportReport(w, *r.EnvReport)
	}
	rows := []struct {
		mark string
		desc string
		keys []string
	}{
		{">", "to secrets", r.Plan.ToSecret},
		{"+", "new", r.Plan.New},
		{"~", "changed", r.Plan.Changed},
		{"=", "unchanged", r.Plan.Unchanged},
		{"!", "skipped, key is a secret", r.Plan.Secret},
		{"-", "skipped, set by the source platform", r.Plan.Platform},
	}
	for _, row := range rows {
		for _, k := range row.keys {
			_, _ = fmt.Fprintf(w, "%s %s (%s)\n", row.mark, k, row.desc)
		}
	}
	switch {
	case r.DryRun:
		_, _ = fmt.Fprintf(w, "dry run: nothing saved for app %q\n", name)
	case r.Applied || r.Saved:
		_, _ = fmt.Fprintf(w, "saved env for app %q (%d new, %d changed, %d to secrets)\n", name, len(r.Plan.New), len(r.Plan.Changed), r.SecretsSet)
	default:
		_, _ = fmt.Fprintf(w, "nothing to change for app %q\n", name)
	}
	if keys := buildTimeEnvKeys(r.Plan.New, r.Plan.Changed); len(keys) > 0 {
		_, _ = fmt.Fprintf(w, "note: build-time keys (%s) are inlined into the frontend bundle at build time, so runtime env does not change the browser code; supply them to the build (build.args with a Dockerfile, or a committed .env.production) and rebuild\n", strings.Join(keys, ", "))
	}
}

// buildTimeEnvPrefixes are frontend frameworks' public env prefixes, whose
// values are compiled into client bundles rather than read at runtime.
var buildTimeEnvPrefixes = []string{"NEXT_PUBLIC_", "VITE_", "REACT_APP_"}

func buildTimeEnvKeys(groups ...[]string) []string {
	var out []string
	for _, keys := range groups {
		for _, k := range keys {
			for _, p := range buildTimeEnvPrefixes {
				if strings.HasPrefix(k, p) {
					out = append(out, k)
					break
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func runAppsEnvExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env export", "print the result as JSON to stdout and nothing else", stderr)
	var out, format string
	var reveal, maskAll bool
	fs.StringVar(&out, "out", "", "write to this file instead of stdout")
	fs.BoolVar(&reveal, "reveal", false, "include sensitive and secret values; asks for your password (and authenticator code) interactively")
	fs.StringVar(&format, "format", "dotenv", "dotenv or json (json needs --reveal)")
	fs.BoolVar(&maskAll, "mask-all", false, "write every value empty, plain ones included")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps env export <name> [--out FILE] [--reveal] [--format dotenv|json] [flags]\n\nWrites an app's env vars as .env text. Without --reveal, sensitive and\nsecret keys are written empty with a comment.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps env export", "app name")
	if !ok {
		return exitUsage
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var text string
	if reveal {
		var err error
		if text, err = exportRevealed(ctx, client, name, format, stderr); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	} else {
		if format != "dotenv" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--format %s needs --reveal; the masked export is dotenv only", format))
		}
		app, err := client.GetApp(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get app %q: %w", name, err))
		}
		secretKeys, err := appSecretKeys(ctx, client, name, app.SecretEnv)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		env := app.Env
		if maskAll {
			env = make(map[string]string, len(app.Env))
			for k := range app.Env {
				env[k] = apiclient.MaskedEnvValue
			}
		}
		text = renderDotenv(env, secretKeys)
	}

	if out == "" {
		// --format json is already JSON, so it is written as is.
		if format == "json" {
			_, _ = io.WriteString(stdout, text)
			return exitOK
		}
		return writeResult(stdout, stderr, of, map[string]any{"app": name, "dotenv": text}, func() {
			_, _ = io.WriteString(stdout, text)
		})
	}
	if err := writeSecretFile(out, []byte(text)); err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("write %q: %v", out, err))
	}
	lines := strings.Count(text, "\n")
	return writeResult(stdout, stderr, of, map[string]any{"app": name, "out": out, "lines": lines}, func() {
		_, _ = fmt.Fprintf(stdout, "wrote %d line(s) to %s\n", lines, out)
	})
}

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/glincker/levelrail/internal/apiclient"
)

type envEditResult struct {
	App     string   `json:"app"`
	Added   []string `json:"added"`
	Changed []string `json:"changed"`
	Removed []string `json:"removed"`
	Saved   bool     `json:"saved"`
	Applied bool     `json:"applied"`
}

// runAppsEnvEdit implements "apps env edit <name>": edit plain variables in $EDITOR.
func runAppsEnvEdit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "apps env edit", "print the result as JSON", stderr)
	var yes, apply, noApply bool
	fs.BoolVar(&yes, "yes", false, "save without asking after the editor closes")
	fs.BoolVar(&apply, "apply", false, "restart the app now so the new env reaches the running container")
	fs.BoolVar(&noApply, "no-apply", false, "leave the change pending even when apps.env_apply_on_set is on")
	retry := bindEnvRetryFlags(fs, lookupEnv)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps env edit <name> [flags]\n\nOpens the app's plain variables in $VISUAL or $EDITOR, shows which names were\nadded, changed or removed and asks before saving. Sensitive values show as\n%s and are not written back unless you replace them. Secrets are listed as\ncomments only. Deleting a line removes the variable.\n\nFlags:\n", prog, apiclient.MaskedEnvValue)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps env edit", "app name")
	if !ok {
		return exitUsage
	}
	if envApplyConflict(stderr, prog, apply, noApply) {
		return exitUsage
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
	if bound, berr := client.ListBoundEnv(ctx, name); berr == nil {
		for _, b := range bound {
			secretKeys = append(secretKeys, b.Key)
		}
	}

	original := renderEnvEditBuffer(name, app.Env, secretKeys)
	edited, err := editInTempFile(pickEditor(lookupEnv), original)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	req, result, err := planEnvEdit(original, edited, app.Env, secretKeys)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	result.App = name
	if len(req.Set) == 0 && len(req.Unset) == 0 {
		_, _ = fmt.Fprintln(stderr, "no changes, nothing saved")
		return writeScheduledTaskResult(stdout, stderr, of, result, func() {})
	}

	printEnvNameDiff(stderr, result.Added, result.Changed, result.Removed)
	warnEnvSecrets(ctx, client, stderr, name, envImportPlan{New: result.Added, Changed: result.Changed, Merged: req.Set})
	if !yes {
		if err := confirmYes(stderr, "Save this change?"); err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("nothing saved: %v", err))
		}
	}
	saved, err := mergeEnv(ctx, client, prog, name, app, *retry, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	doApply, reason := resolveEnvApply(ctx, client, apply, noApply)
	result.Saved, result.Applied = true, doApply
	code := writeScheduledTaskResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "saved env for app %q (%d added, %d changed, %d removed)\n", name, len(result.Added), len(result.Changed), len(result.Removed))
	})
	hintOut := stdout
	if of.Format == outputJSON || of.Query != "" {
		hintOut = io.Discard
	}
	if len(saved.RebuildKeys) > 0 {
		_, gerr := client.GetGitSource(ctx, name)
		printRebuildHint(hintOut, prog, name, saved.RebuildKeys, gerr == nil)
	}
	if applyCode := afterConfigWriteReason(ctx, client, prog, name, doApply, reason, hintOut, stderr); code == exitOK {
		code = applyCode
	}
	return code
}

// renderEnvEditBuffer writes editable plain variables; secrets and unparsable names stay comments so they are never written.
func renderEnvEditBuffer(name string, env map[string]string, secretKeys []string) string {
	secrets := map[string]bool{}
	for _, k := range secretKeys {
		secrets[k] = true
	}
	var plain, other []string
	for k := range env {
		switch {
		case secrets[k]:
		case validEnvKey(k):
			plain = append(plain, k)
		default:
			other = append(other, k)
		}
	}
	sort.Strings(plain)
	sort.Strings(other)

	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "# Variables of app %s. Save and close to review; delete a line to remove it.\n# %s is a hidden value: leave it to keep it, or replace it.\n", name, apiclient.MaskedEnvValue)
	for _, k := range plain {
		b.WriteString(k + "=" + quoteDotenvValue(env[k]) + "\n")
	}
	for _, k := range other {
		b.WriteString("# not editable here: " + strings.ReplaceAll(k, "\n", " ") + "\n")
	}
	for _, k := range slices.Compact(slices.Sorted(slices.Values(secretKeys))) {
		b.WriteString("# secret or linked, not editable here: " + k + "\n")
	}
	return b.String()
}

// editInTempFile keeps the values on disk only while the editor runs, in a private directory.
func editInTempFile(editor, content string) (string, error) {
	dir, err := os.MkdirTemp("", "env-edit-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// Catch signals so a kill or Ctrl-C cannot skip the removal; Ctrl-C belongs to the editor.
	sigs := make(chan os.Signal, 4)
	done := make(chan struct{})
	var stopped atomic.Bool
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer func() { signal.Stop(sigs); close(done) }()
	go func() {
		for {
			select {
			case s := <-sigs:
				if s != os.Interrupt {
					stopped.Store(true)
					_ = os.RemoveAll(dir)
				}
			case <-done:
				return
			}
		}
	}()

	path := filepath.Join(dir, "variables.sh")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return "", err
	}
	if err := editorRunner(editor, path); err != nil {
		return "", err
	}
	if stopped.Load() {
		return "", errors.New("interrupted, nothing saved")
	}
	edited, err := os.ReadFile(path) //nolint:gosec // the temp file this command just created
	if err != nil {
		return "", err
	}
	return string(edited), nil
}

// planEnvEdit diffs the two buffers, not the stored env, so untouched lines are never sent.
// Errors name keys and line numbers, never values.
func planEnvEdit(original, edited string, stored map[string]string, secretKeys []string) (apiclient.EnvMergeRequest, envEditResult, error) {
	req := apiclient.EnvMergeRequest{Set: map[string]string{}}
	res := envEditResult{Added: []string{}, Changed: []string{}, Removed: []string{}}
	if strings.TrimSpace(edited) == "" {
		return req, res, newValidationError("the file is empty, nothing saved")
	}
	parse := func(text string) map[string]string {
		out := map[string]string{}
		for _, e := range parseEnvFileBytes([]byte(text)) {
			out[e.Key] = e.Value
		}
		return out
	}
	before, after := parse(original), parse(edited)

	for k, v := range after {
		old, shown := before[k]
		if shown && old == v {
			continue
		}
		if slices.Contains(secretKeys, k) {
			return req, res, newValidationError("%s is a secret or linked variable; nothing saved, change it with \"apps secrets set\"", k)
		}
		if strings.Contains(v, apiclient.MaskedEnvValue) {
			return req, res, newValidationError("%s: the hidden value placeholder is not a value; nothing saved, type the whole new value", k)
		}
		if _, exists := stored[k]; exists {
			res.Changed = append(res.Changed, k)
		} else {
			res.Added = append(res.Added, k)
		}
		req.Set[k] = v
	}
	for k := range before {
		if _, kept := after[k]; !kept {
			res.Removed = append(res.Removed, k)
		}
	}
	// A line the parser drops would otherwise read as a removal, so any bad edit stops the save.
	_, report := scanEnvFile([]byte(edited))
	for _, r := range report.Rejected {
		if _, changed := req.Set[r.Key]; changed || r.Key == "" || !validEnvKey(r.Key) {
			return req, res, newValidationError("nothing saved, %s", describeEnvIssue(r))
		}
	}
	sort.Strings(res.Added)
	sort.Strings(res.Changed)
	sort.Strings(res.Removed)
	req.Unset = res.Removed
	return req, res, nil
}

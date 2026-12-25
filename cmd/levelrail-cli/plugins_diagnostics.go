package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runPluginsLogs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 7e78e4581863
	fs, tokenP, apiP, profP, jsonP, outP, qP := apiFlagSet(prog, "plugins logs", "print the diagnostics as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pluginsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profP, jsonP, outP, qP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "plugins logs", "plugin name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	d, err := client.GetPluginDiagnostics(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plugin logs %q: %w (list plugins with: %s plugins list)", name, err, prog))
	}
	return writeScheduledTaskResult(stdout, stderr, of, d, func() { printPluginDiagnostics(stdout, prog, d) })
}

func printPluginDiagnostics(out io.Writer, prog string, d apiclient.PluginDiagnostics) {
	line := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	line("%s: %s (running: %t), failures since last good start: %d", d.Name, d.State, d.Running, d.Failures)
	if d.LastError != "" {
		line("last error: %s", d.LastError)
	}
	if d.NextRetryAt != "" {
		line("next retry: %s (retry now with: %s plugins restart %s)", d.NextRetryAt, prog, d.Name)
	}
	if d.ExitCode != nil {
		line("exit code: %d", *d.ExitCode)
	}
	if d.CapturedAt != "" {
		line("captured at: %s", d.CapturedAt)
	}
	if d.OutputWithheld {
		line("Output is hidden because this plugin had received a credential")
		return
	}
	if len(d.Output) == 0 {
		line("no output kept since the control plane started")
		return
	}
	note := ""
	if d.Truncated {
		note = ", shortened"
	}
	line("last output%s:", note)
	line("%s", strings.Join(d.Output, "\n"))
}

func runPluginsTrustUses(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiP, profP, jsonP, outP, qP := apiFlagSet(prog, "plugins trust uses", "print the uses as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pluginsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profP, jsonP, outP, qP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "plugins trust uses", "key id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	uses, err := client.GetPluginKeyUses(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plugins signed by %q: %w (list keys with: %s plugins trust list)", id, err, prog))
	}
	return writeScheduledTaskResult(stdout, stderr, of, uses, func() { printPluginKeyUses(stdout, uses) })
}

func printPluginKeyUses(out io.Writer, u apiclient.PluginKeyUses) {
	if len(u.Plugins) == 0 {
		_, _ = fmt.Fprintln(out, "no installed plugin is signed by this key")
		return
	}
	for _, p := range u.Plugins {
		_, _ = fmt.Fprintf(out, "plugin %q (%s, %s) stops running\n", p.Name, p.Kind, p.State)
	}
}

// runPluginsTrustRemove prints the affected plugins and asks before removing a key that signs any.
// Without a terminal it goes ahead, so scripts written before the question keep working.
func runPluginsTrustRemove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiP, profP, jsonP, outP, qP := apiFlagSet(prog, "plugins trust remove", "print the result as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pluginsUsage(prog)) }
	yes := fs.Bool("yes", false, "do not ask before removing a key that signs installed plugins")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profP, jsonP, outP, qP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "plugins trust remove", "key id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("remove trusted key %q: %w", id, err))
	}
	uses, usesErr := client.GetPluginKeyUses(ctx, id)
	ask := !*yes && !ciMode && composeRestoreIsTTY(stdinSource)
	question := ""
	switch {
	case usesErr != nil:
		_, _ = fmt.Fprintf(stderr, "warning: could not check which plugins this key signs: %v\n", usesErr)
		question = "Stop trusting this key"
	case len(uses.Plugins) > 0:
		printPluginKeyUses(stderr, uses)
		question = fmt.Sprintf("Stop trusting this key and stop %d plugin(s)", len(uses.Plugins))
	}
	if ask && question != "" {
		if err := confirmAction(stdinSource, stderr, question, false, "--yes"); err != nil {
			return fail(err)
		}
	}
	var err error
	// Only a person who answered is bound to the list they saw.
	if ask && uses.Fingerprint != "" {
		err = client.RemovePluginKeyConfirmed(ctx, id, uses.Fingerprint)
	} else {
		err = client.RemovePluginKey(ctx, id)
	}
	if err != nil {
		return fail(err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"key_id": id, "status": "removed"}, func() {
		_, _ = fmt.Fprintf(stdout, "key %s no longer trusted; plugins it signed stop at the next supervisor pass\n", id)
	})
}

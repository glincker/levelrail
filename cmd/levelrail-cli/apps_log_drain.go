package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/fielddesc"
)

// runAppsLogDrain dispatches "apps log-drain <verb> [flags]" to one of
// get/set/clear, mirroring runApps' own top-level dispatch shape.
func runAppsLogDrain(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsLogDrainUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsLogDrainUsage(prog))
		return exitOK
	case "get":
		return runAppsLogDrainGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		if drainAllSelected(args[1:]) {
			return runAppsLogDrainSetAll(prog, args[1:], stdout, stderr, lookupEnv)
		}
		return runAppsLogDrainSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "missed":
		return runAppsLogDrainMissed(prog, args[1:], stdout, stderr, lookupEnv)
	case "resend":
		return runAppsLogDrainResend(prog, args[1:], stdout, stderr, lookupEnv)
	case "clear":
		return runAppsLogDrainClear(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps log-drain subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsLogDrainUsage(prog))
		return exitUsage
	}
}

func appsLogDrainUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps log-drain get <name> [flags]     show an app's configured log drain
  %[1]s apps log-drain set <name> [flags]   configure or change a log drain
  %[1]s apps log-drain set --all|--project ID|--app NAME [flags]   one drain for many apps
  %[1]s apps log-drain clear <name> [flags]   remove an app's log drain
  %[1]s apps log-drain missed <name> [flags]   show the lines the drain never received
  %[1]s apps log-drain resend <name> [flags]   send those lines again

Forwards an app's container logs to an external HTTP, syslog, Splunk HEC or Elasticsearch/OpenSearch sink, in
addition to (never instead of) the built-in node-local log store.

Run "%[1]s apps log-drain <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsLogDrainGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps log-drain get", "print the log drain as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps log-drain get <name> [flags]\n\nShows an app's currently configured log drain.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "apps log-drain get", "app name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	drain, err := client.GetLogDrain(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get log drain for app %q: %w", name, err))
	}

	return writeScheduledTaskResult(stdout, stderr, of, drain, func() { printLogDrainHuman(stdout, drain) })
}

func runAppsLogDrainSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps log-drain set", "print the log drain as JSON to stdout and nothing else", stderr)
	var disabled bool
	descFlags := registerDescriptorFlags(fs, fielddesc.LogDrain)
	fs.BoolVar(&disabled, "disabled", false, "pause forwarding, or resume it with --disabled=false (a new drain starts enabled)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps log-drain set <name> [flags]\n\nConfigures an app's log drain, additive to the built-in log store. A new drain needs\n--type and --target; on an existing one only the supplied flags change (--disabled=false resumes).\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "apps log-drain set", "app name")
	if !ok {
		return exitUsage
	}
	fields := map[string]any{}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "type":
			fields["type"] = *descFlags["type"]
		case "target":
			fields["target"] = *descFlags["target"]
		case "header-name":
			fields["header_name"] = *descFlags["header-name"]
		case "index":
			fields["index"] = *descFlags["index"]
		case "username":
			fields["username"] = *descFlags["username"]
		case "disabled":
			fields["enabled"] = !disabled
		}
	})
	file := *descFlags["header-value-file"]
	tokenFile := *descFlags["token-file"]
	if len(fields) == 0 && file == "" && tokenFile == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps log-drain set requires at least one setting flag\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	// Type and target can only be checked together; with one of them the server checks the merged drain.
	typeFlag, targetFlag := *descFlags["type"], *descFlags["target"]
	if res, ok := fielddesc.Get(fielddesc.LogDrain); ok && typeFlag != "" && targetFlag != "" {
		if msg := fielddesc.FirstProblem(res.Validate(map[string]string{"type": typeFlag, "target": targetFlag})); msg != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--%s", msg))
		}
	}

	if file != "" {
		raw, rerr := os.ReadFile(file) //nolint:gosec // operator-chosen path, the same as the other *-file flags
		if rerr != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("read --header-value-file: %v", rerr))
		}
		fields["header_value"] = strings.TrimRight(string(raw), "\r\n")
	}

	if tokenFile != "" {
		raw, rerr := os.ReadFile(tokenFile) //nolint:gosec // operator-chosen path, the same as the other *-file flags
		if rerr != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("read --token-file: %v", rerr))
		}
		fields["token"] = strings.TrimRight(string(raw), "\r\n")
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	drain, err := client.UpdateLogDrain(context.Background(), name, fields)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set log drain for app %q: %w", name, err))
	}

	return writeScheduledTaskResult(stdout, stderr, of, drain, func() { printLogDrainHuman(stdout, drain) })
}

func runAppsLogDrainClear(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps log-drain clear", "print {\"cleared\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps log-drain clear <name> [flags]\n\nRemoves an app's log drain.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "apps log-drain clear", "app name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if err := client.ClearLogDrain(context.Background(), name); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clear log drain for app %q: %w", name, err))
	}

	return writeScheduledTaskResult(stdout, stderr, of, map[string]bool{"cleared": true}, func() { _, _ = fmt.Fprintf(stdout, "log drain removed for app %q\n", name) })
}

func printLogDrainHuman(out io.Writer, d logDrainResource) {
	status := "enabled"
	if !d.Enabled {
		status = "disabled"
	}
	_, _ = fmt.Fprintf(out, "app:    %s\ntype:   %s\ntarget: %s\nstatus: %s\n", d.AppName, d.Type, d.Target, status)
	if d.Index != "" {
		_, _ = fmt.Fprintf(out, "index:  %s\n", d.Index)
	}
	if d.Username != "" {
		_, _ = fmt.Fprintf(out, "user:   %s\n", d.Username)
	}
	if d.TokenSet {
		_, _ = fmt.Fprintln(out, "token:  (stored, not shown)")
	}
	if d.HeaderName != "" {
		_, _ = fmt.Fprintf(out, "header: %s (value stored, not shown)\n", d.HeaderName)
	}
	printLogDrainDelivery(out, d.Delivery)
}

func printLogDrainDelivery(out io.Writer, d *apiclient.LogDrainDelivery) {
	if d == nil {
		return
	}
	last := "never"
	if d.LastSuccessAt != nil {
		last = d.LastSuccessAt.UTC().Format(time.RFC3339)
	}
	switch d.State {
	case "failing":
		_, _ = fmt.Fprintf(out, "delivery: failing, %s (%d batches in a row, %d lines dropped, last success %s)\nfix:    %s\n",
			d.LastError, d.Failures, d.DroppedLines, last, d.Fix)
	case "ok":
		_, _ = fmt.Fprintf(out, "delivery: ok, last batch sent %s\n", last)
	default:
		_, _ = fmt.Fprintln(out, "delivery: no data yet")
	}
}

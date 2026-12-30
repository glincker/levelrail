package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"time"
)

// parityVerb is one thin verb over a single API call; extra flags and the call live in the closures.
type parityVerb struct {
	label    string
	args     string
	nArgs    int
	jsonHelp string
	flags    func(fs *flag.FlagSet)
	call     func(ctx context.Context, c *Client, pos []string) (any, error)
	human    func(stdout io.Writer, v any, pos []string)
}

func printJSONHuman(stdout io.Writer, v any) {
	// ref: c4438bef4775
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		_, _ = fmt.Fprintln(stdout, v)
		return
	}
	_, _ = fmt.Fprintln(stdout, string(escapeC1(b)))
}

func runParityVerb(prog string, v parityVerb, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, v.label, v.jsonHelp, stderr)
	if v.flags != nil {
		v.flags(fs)
	}
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s %s %s [flags]\n\nFlags:\n", prog, v.label, v.args))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, v.label, v.args, v.nArgs)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := v.call(context.Background(), client, pos)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %v: %w", v.label, pos, err))
	}
	return writeResult(stdout, stderr, of, res, func() { v.human(stdout, res, pos) })
}

func runParityGroup(prog, group string, verbs map[string]parityVerb, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <subcommand> ...\n\nSubcommands:\n", prog, group)
		names := make([]string, 0, len(verbs))
		for name := range verbs {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			_, _ = fmt.Fprintf(stderr, "  %s %s\n", name, verbs[name].args)
		}
		return exitUsage
	}
	v, found := verbs[args[0]]
	if !found {
		return usageError(stderr, prog, fmt.Sprintf("unknown %s subcommand %q", group, args[0]))
	}
	return runParityVerb(prog, v, args[1:], stdout, stderr, lookupEnv)
}

func doneHuman(msg string) func(io.Writer, any, []string) {
	return func(out io.Writer, _ any, pos []string) { _, _ = fmt.Fprintf(out, "%s %v\n", msg, pos) }
}

func composeServiceVerbs() map[string]parityVerb {
	verbs := map[string]parityVerb{}
	for _, action := range []string{"start", "stop", "restart"} {
		verbs[action] = parityVerb{
			label: "apps compose-service " + action, args: "<app> <service>", nArgs: 2,
			jsonHelp: "print the API result as JSON to stdout and nothing else",
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				res, err := c.ComposeServiceAction(ctx, pos[0], pos[1], action)
				if err == nil && res == nil {
					res = map[string]any{"app": pos[0], "service": pos[1], "action": action, "ok": true}
				}
				return res, err
			},
			human: doneHuman(action + " requested for"),
		}
	}
	var since, from, to, q string
	verbs["logs"] = parityVerb{
		label: "apps compose-service logs", args: "<app> <service>", nArgs: 2,
		jsonHelp: "print entries as a JSON array to stdout and nothing else",
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&since, "since", "", "how far back to search, e.g. \"1h\" (default: the server window)")
			fs.StringVar(&from, "from", "", "RFC3339 start of the window (overrides --since)")
			fs.StringVar(&to, "to", "", "RFC3339 end of the window (default: now)")
			fs.StringVar(&q, "q", "", "search expression")
		},
		call: func(ctx context.Context, c *Client, pos []string) (any, error) {
			ft, tt, err := resolveTimeRange(timeRangeFlags{since: since, from: from, to: to}, time.Now())
			if err != nil {
				return nil, err
			}
			return c.ComposeServiceLogs(ctx, pos[0], pos[1], ft, tt, q)
		},
		human: func(out io.Writer, v any, _ []string) {
			if entries, ok := v.([]logEntryResource); ok {
				printLogEntriesHuman(out, entries)
			}
		},
	}
	return verbs
}

func runAppsComposeService(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runParityGroup(prog, "apps compose-service", composeServiceVerbs(), args, stdout, stderr, lookupEnv)
}

func volumeBackupPinVerb(pin bool) parityVerb {
	name, msg := "unpin", "unpinned backup"
	if pin {
		name, msg = "pin", "pinned backup"
	}
	return parityVerb{
		label: "app-volume-backups " + name, args: "<app> <volume> <backup-id>", nArgs: 3,
		jsonHelp: "print {\"pinned\": bool} as JSON to stdout and nothing else",
		call: func(ctx context.Context, c *Client, pos []string) (any, error) {
			return map[string]bool{"pinned": pin}, c.SetVolumeBackupPin(ctx, pos[0], pos[1], pos[2], pin)
		},
		human: doneHuman(msg),
	}
}

func runAppVolumeBackupsPin(prog string, pin bool, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runParityVerb(prog, volumeBackupPinVerb(pin), args, stdout, stderr, lookupEnv)
}

func databaseParityVerbs() map[string]parityVerb {
	var backupID string
	return map[string]parityVerb{
		"restore-preview": {
			label: "databases restore-preview", args: "<database> --backup-id <id>", nArgs: 1,
			jsonHelp: "print the preview as JSON to stdout and nothing else",
			flags: func(fs *flag.FlagSet) {
				fs.StringVar(&backupID, "backup-id", "", "backup history id to preview (required)")
			},
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				if backupID == "" {
					return nil, newValidationError("--backup-id is required")
				}
				return c.GetDatabaseRestorePreview(ctx, pos[0], backupID)
			},
			human: func(out io.Writer, v any, _ []string) { printJSONHuman(out, v) },
		},
		"branch-capabilities": {
			label: "databases branch-capabilities", args: "<database>", nArgs: 1,
			jsonHelp: "print the capabilities as JSON to stdout and nothing else",
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				return c.GetDatabaseBranchCapabilities(ctx, pos[0])
			},
			human: func(out io.Writer, v any, _ []string) { printJSONHuman(out, v) },
		},
		"keys": {
			label: "databases keys", args: "<database>", nArgs: 1,
			jsonHelp: "print the keys as JSON to stdout and nothing else",
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				return c.ListDatabaseKeys(ctx, pos[0])
			},
			human: func(out io.Writer, v any, _ []string) { printJSONHuman(out, v) },
		},
	}
}

func runDatabasesParity(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runParityVerb(prog, databaseParityVerbs()[verb], args, stdout, stderr, lookupEnv)
}

// pending-settings replaces the whole stored settings, so only flags that were passed are sent as non-zero.
func runDatabasesPendingSettings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] != "set" {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s databases pending-settings set <database> [--version V] [--existing-volume reuse|discard] [--confirm-volume NAME] [--backup-target ID] [--backup-schedule CRON] [--backup-retain N] [--backup-retain-days N]\n", prog)
		return exitUsage
	}
	var version, existing, confirm, target, schedule string
	var retain, retainDays int
	verb := parityVerb{
		label: "databases pending-settings set", args: "<database>", nArgs: 1,
		jsonHelp: "print {\"updated\": true} as JSON to stdout and nothing else",
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&version, "version", "", "engine version")
			fs.StringVar(&existing, "existing-volume", "", "reuse or discard a leftover volume")
			fs.StringVar(&confirm, "confirm-volume", "", "volume name, required to discard a leftover volume")
			fs.StringVar(&target, "backup-target", "", "backup target id")
			fs.StringVar(&schedule, "backup-schedule", "", "backup cron schedule"+scheduleWordsHelp)
			fs.IntVar(&retain, "backup-retain", 0, "backups to keep")
			fs.IntVar(&retainDays, "backup-retain-days", 0, "days to keep backups")
		},
		call: func(ctx context.Context, c *Client, pos []string) (any, error) {
			words, werr := scheduleFromWords("backup-schedule", &schedule)
			if werr != nil {
				return nil, werr
			}
			body := map[string]any{
				"version": version, "existing_volume": existing, "confirm_volume": confirm,
				"backup_target_id": target, "backup_schedule": schedule,
				"backup_retain": retain, "backup_retain_days": retainDays,
			}
			if err := c.UpdatePendingDatabaseSettings(ctx, pos[0], body); err != nil {
				return nil, err
			}
			words.print(stderr, "")
			return map[string]bool{"updated": true}, nil
		},
		human: doneHuman("updated pending settings of"),
	}
	return runParityVerb(prog, verb, args[1:], stdout, stderr, lookupEnv)
}

func runAppsVitalsRotateKey(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	verb := parityVerb{
		label: "apps vitals rotate-key", args: "<app>", nArgs: 1,
		jsonHelp: "print the result as JSON to stdout and nothing else",
		call: func(ctx context.Context, c *Client, pos []string) (any, error) {
			return c.RotateAppVitalsKey(ctx, pos[0])
		},
		human: doneHuman("rotated web vitals key of"),
	}
	return runParityVerb(prog, verb, args, stdout, stderr, lookupEnv)
}

// writeLogDownload writes a downloaded log to path (new file, 0600) or stdout when path is empty.
func writeLogDownload(stdout io.Writer, path string, data []byte) error {
	if path == "" {
		_, err := stdout.Write(data)
		return err
	}
	f, err := openSecretFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

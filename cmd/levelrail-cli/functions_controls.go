package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// runFunctionsControls handles "functions settings|versions|rollback".
func runFunctionsControls(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "functions "+verb, "print the result as JSON to stdout and nothing else", stderr)
	timeout := fs.Duration("timeout", 0, "request timeout while a sleeping function wakes, such as 45s; 0 restores the server default (settings)")
	concurrency := fs.Int("concurrency", 0, "most requests held at once while it wakes; 0 restores the server default (settings)")
	idle := fs.Duration("idle", 0, "idle time before the function sleeps, 5m to 168h (settings)")
	memory := fs.String("memory", "", "memory limit such as 512Mi; 0 removes it (settings)")
	to := fs.String("to", "", "deploy ID to roll back to, default the newest earlier version (rollback)")
	pin := fs.Bool("pin", false, "also lock publishing so a new build cannot replace this version (rollback)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s functions %s <name> [flags]\n\nsettings: [--timeout 45s] [--concurrency 20] [--idle 10m] [--memory 512Mi]\nrollback: [--to <deploy id>] [--pin]\n\nFlags:\n", prog, verb)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "functions "+verb, "function name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	switch verb {
	case "settings":
		if set["memory"] {
			// The client would resend a PUT on 429 or 503.
			apiclient.WithRetry(apiclient.RetryPolicy{})(client)
			_, _ = fmt.Fprintln(stderr, fnMemoryNote)
			if err := changeFunctionMemory(ctx, client, name, *memory); err != nil {
				return reportError(stdout, stderr, jsonOut, fmt.Errorf("set memory limit of %q: %w", name, err))
			}
		}
		return functionSettings(ctx, client, name, set, *timeout, *concurrency, *idle, of, stdout, stderr, jsonOut)
	case "versions":
		versions, err := client.ListFunctionVersions(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list versions of %q: %w", name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, versions, func() {
			for _, v := range versions {
				mark := ""
				if v.Live {
					mark = " live"
				}
				_, _ = fmt.Fprintf(stdout, "%-14s %-10s %s  %s%s\n", shortID(v.DeployID), v.Status, v.StartedAt.Format(time.RFC3339), v.Image, mark)
			}
		})
	default:
		if err := client.RollbackFunction(ctx, name, *to, *pin); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("roll back %q: %w", name, err))
		}
		_, _ = fmt.Fprintf(stdout, "function %q rolled back\n", name)
		return exitOK
	}
}

// changeFunctionMemory reads the function's settings first, so an app that is not a function is refused.
func changeFunctionMemory(ctx context.Context, client *Client, name, value string) error {
	var limit int64
	if value != "0" {
		n, err := parseOptionalMemory(value)
		if err != nil || n <= 0 {
			return newValidationError("--memory needs a size such as 512Mi, or 0 to remove the limit")
		}
		limit = n
	}
	if _, err := client.GetFunctionSettings(ctx, name); err != nil {
		return err
	}
	return setFunctionMemory(ctx, client, name, limit)
}

func functionSettings(ctx context.Context, client *Client, name string, set map[string]bool, timeout time.Duration, concurrency int, idle time.Duration, of outputFlags, stdout, stderr io.Writer, jsonOut bool) int {
	if set["timeout"] || set["concurrency"] {
		var u apiclient.FunctionSettingsUpdate
		if set["timeout"] {
			s := int(timeout / time.Second)
			u.RequestTimeoutSeconds = &s
		}
		if set["concurrency"] {
			u.MaxConcurrency = &concurrency
		}
		if _, err := client.SetFunctionSettings(ctx, name, u); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("update settings of %q: %w", name, err))
		}
	}
	if set["idle"] {
		if _, err := client.SetAppSleepHold(ctx, name, int(idle/time.Minute), true); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("set idle period of %q: %w", name, err))
		}
	}
	s, err := client.GetFunctionSettings(ctx, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get settings of %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, s, func() {
		_, _ = fmt.Fprintf(stdout, "idle %dm\nport %d\nmemory %d bytes\ncpu %d nano\ntimeout %ds (effective %ds)\nconcurrency %d (effective %d)\n",
			s.IdleMinutes, s.Port, s.MemoryBytes, s.NanoCPUs, s.RequestTimeoutSeconds, s.EffectiveTimeoutSeconds, s.MaxConcurrency, s.EffectiveConcurrency)
	})
}

// runFunctionsCapture shows input capture, or turns it on or off.
func runFunctionsCapture(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "functions capture"
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print the setting as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <name> [on|off] [flags]\n\nStored inputs are what invoke --replay repeats.\n\nFlags:\n", prog, label)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos := fs.Args()
	if len(pos) < 1 || len(pos) > 2 || (len(pos) == 2 && pos[1] != "on" && pos[1] != "off") {
		_, _ = fmt.Fprintf(stderr, "%s: %s takes a function name and an optional on or off\n\n", prog, label)
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var (
		res apiclient.FunctionCapture
		err error
	)
	if len(pos) == 2 {
		res, err = client.SetFunctionCapture(context.Background(), pos[0], pos[1] == "on")
	} else {
		res, err = client.GetFunctionCapture(context.Background(), pos[0])
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("input capture of function %q: %w", pos[0], err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		state := "off"
		if res.Enabled {
			state = "on"
		}
		_, _ = fmt.Fprintf(stdout, "input capture: %s\n", state)
	})
}

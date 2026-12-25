package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

const functionsQueueUsage = `Usage:
  %[1]s functions queue status <name>
  %[1]s functions queue release <name>     send the waiting calls now
  %[1]s functions queue retry <name> [--yes]   queue the given up calls again
  %[1]s functions queue skip <name> [--id <call id>]   give up one waiting call, the oldest by default
  %[1]s functions queue drop <name> [--yes]            give up all waiting calls
`

func runFunctionsQueue(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 378708b0e00a
	if len(args) == 0 {
		_, _ = fmt.Fprintf(stderr, functionsQueueUsage, prog)
		return exitUsage
	}
	switch args[0] {
	case "status", "release", "retry", "skip", "drop":
	default:
		_, _ = fmt.Fprintf(stderr, functionsQueueUsage, prog)
		return exitUsage
	}
	verb := args[0]
	label := "functions queue " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	id := fs.String("id", "", "the call to skip (skip)")
	yes := fs.Bool("yes", false, "confirm the calls shown (drop, retry)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, functionsQueueUsage+"\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, label, "function name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var body map[string]any
	if verb == "status" || verb == "drop" || verb == "retry" {
		q, err := client.GetFunctionQueue(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get queue of %q: %w", name, err))
		}
		show := func() {
			_, _ = fmt.Fprintf(stdout, "%s: %d waiting, %d running, %d given up in the last day\n", name, q.Waiting, q.Running, q.GivenUpRecent)
			if q.Reason != "" {
				_, _ = fmt.Fprintf(stdout, "held: %s\n", q.Reason)
			}
			if q.OldestWaiting != nil {
				_, _ = fmt.Fprintf(stdout, "oldest waiting since %s\n", q.OldestWaiting.UTC().Format(time.RFC3339))
			}
			if q.LastGiveUpNote != "" {
				_, _ = fmt.Fprintf(stdout, "last given up: %s\n", q.LastGiveUpNote)
			}
		}
		if verb == "status" {
			return writeScheduledTaskResult(stdout, stderr, of, q, show)
		}
		count, what, ask := q.Waiting, "waiting calls", "give up"
		body = map[string]any{"up_to_id": q.UpToID, "waiting": q.Waiting}
		if verb == "retry" {
			count, what, ask = q.Retryable, "given up calls to retry", "send again"
			body = map[string]any{"count": q.Retryable}
		}
		if count == 0 {
			_, _ = fmt.Fprintf(stdout, "%s has no %s\n", name, what)
			return exitOK
		}
		if !*yes {
			show()
			_, _ = fmt.Fprintf(stdout, "add --yes to %s these %d calls\n", ask, count)
			return exitUsage
		}
	}
	if verb == "skip" {
		body = map[string]any{"id": *id}
	}
	n, err := client.ChangeFunctionQueue(ctx, name, verb, body)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s queue of %q: %w", verb, name, err))
	}
	done := map[string]string{"release": "sending now", "retry": "queued again", "skip": "skipped", "drop": "given up"}[verb]
	return writeScheduledTaskResult(stdout, stderr, of, map[string]any{"function": name, "calls": n.Calls, "left": n.Left}, func() {
		_, _ = fmt.Fprintf(stdout, "%d calls of %s %s\n", n.Calls, name, done)
		if n.Left > 0 {
			_, _ = fmt.Fprintf(stdout, "%d left, the queue is full: retry them when it has room\n", n.Left)
		}
	})
}

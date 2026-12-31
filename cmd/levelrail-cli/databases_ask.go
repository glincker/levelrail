package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const databaseAskRan = "run"

// runDatabasesAsk implements "databases ask": a question becomes SQL that is
// printed and never run, plus the status, enable and disable verbs.
func runDatabasesAsk(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "status", "enable", "disable":
			return runDatabasesAskSetting(prog, args[0], args[1:], stdout, stderr, lookupEnv)
		}
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases ask", "print the answer as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, databasesAskUsage(prog))
	client, name, question, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, twoArgCmd{prog, "databases ask", "database name and a quoted question"}, lookupEnv)
	if !ok {
		return exitCode
	}
	ans, err := client.AskDatabase(context.Background(), name, question)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("ask database %q: %w", name, err))
	}
	if ans.Reason != databaseAskRan || ans.SQL == "" {
		msg := ans.Message
		if msg == "" {
			msg = "no query was written (" + ans.Reason + ")"
		}
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("ask database %q: %s", name, msg))
	}
	return writeResult(stdout, stderr, of, ans, func() {
		if ans.Truncated {
			_, _ = fmt.Fprintln(stderr, "warning: only part of the schema was described to the AI provider")
		}
		_, _ = fmt.Fprintln(stdout, ans.SQL)
	})
}

func runDatabasesAskSetting(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "databases ask " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the status as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, databasesAskUsage(prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, label, "database name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	var st apiclient.DatabaseAskStatus
	var err error
	if verb == "status" {
		st, err = client.GetDatabaseAskStatus(context.Background(), name)
	} else {
		st, err = client.SetDatabaseAsk(context.Background(), name, verb == "enable")
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, name, err))
	}
	return writeResult(stdout, stderr, of, st, func() { printDatabaseAskStatus(stdout, st) })
}

func printDatabaseAskStatus(out io.Writer, st apiclient.DatabaseAskStatus) {
	onOff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	_, _ = fmt.Fprintf(out, "instance: %s\ndatabase: %s\n", onOff(st.Enabled), onOff(st.DatabaseEnabled))
	switch {
	case !st.Configured:
		_, _ = fmt.Fprintln(out, "AI provider: not configured")
	case st.Provider == "":
		_, _ = fmt.Fprintln(out, "AI provider: configured")
	default:
		_, _ = fmt.Fprintf(out, "AI provider: %s %s\n", st.Provider, st.Model)
	}
	if !st.Supported {
		_, _ = fmt.Fprintln(out, "engine: no SQL console, questions are not supported")
	}
	_, _ = fmt.Fprintf(out, "sent to the AI provider: %s (never row values)\n", strings.ReplaceAll(strings.Join(st.Sends, ", "), "_", " "))
}

func databasesAskUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases ask <name> "<question>" [flags]
  %[1]s databases ask status|enable|disable <name> [flags]

Turns a question into one read-only SQL statement and prints it. The statement
is never run. Table names, column names, column types and the question are sent
to the AI provider; row values are not. enable and disable need the root
ability; the instance setting ai.database_ask.enabled must also be on.

Flags:
`, prog)
}

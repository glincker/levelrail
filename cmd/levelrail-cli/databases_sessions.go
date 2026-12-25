package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runDatabasesSessions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 5e67b751d12d
	if len(args) > 0 {
		switch args[0] {
		case "cancel", "end":
			return runDatabasesSessionStop(prog, args[0], args[1:], stdout, stderr, lookupEnv)
		case "timeouts":
			return runDatabasesSessionTimeouts(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	var blocked bool
	c, code, ok := parseDBAccess(prog, "databases sessions", "databases sessions <name> [--blocked] [flags]", args, 1, "a database name", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&blocked, "blocked", false, "show only sessions that block or are blocked")
	})
	if !ok {
		return code
	}
	res, err := c.client.GetDatabaseSessions(context.Background(), c.rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("sessions of database %q: %w", c.rest[0], err))
	}
	if blocked {
		res.Sessions = blockingSessions(res.Sessions)
	}
	return c.result(res, func() { printDatabaseSessions(stdout, res) })
}

func blockingSessions(all []apiclient.DatabaseSession) []apiclient.DatabaseSession {
	blockers := map[int64]bool{}
	for _, s := range all {
		for _, id := range s.BlockedBy {
			blockers[id] = true
		}
	}
	out := []apiclient.DatabaseSession{}
	for _, s := range all {
		if blockers[s.ID] || len(s.BlockedBy) > 0 {
			out = append(out, s)
		}
	}
	return out
}

func printDatabaseSessions(out io.Writer, res apiclient.DatabaseSessions) {
	_, _ = fmt.Fprintf(out, "connections: %d of %d    sessions shown: %d\n", res.UsedConnections, res.MaxConnections, len(res.Sessions))
	if !res.Access.BlockingVisible {
		_, _ = fmt.Fprintln(out, "blocking: unknown, not every lock wait could be read")
	}
	for _, s := range res.Access.BlindSpots {
		line := safeTerminalText(s.Locks) + " lock waits not read: " + safeTerminalText(s.Cause)
		if s.Detail != "" {
			line += " (" + safeTerminalText(s.Detail) + ")"
		}
		_, _ = fmt.Fprintln(out, line)
	}
	for _, g := range res.Access.Missing {
		_, _ = fmt.Fprintf(out, "missing: %s\n", safeTerminalText(g))
	}
	for _, s := range res.Sessions {
		printSession(out, s)
	}
}

func sessionOwner(s apiclient.DatabaseSession) string {
	for _, v := range []string{s.LinkedApp, s.App, s.User} {
		if v != "" {
			return safeTerminalText(v)
		}
	}
	return "-"
}

func printSession(out io.Writer, s apiclient.DatabaseSession) {
	_, _ = fmt.Fprintf(out, "\n%d  %s  %s  transaction %ds  state %ds  started %s\n",
		s.ID, sessionOwner(s), safeTerminalText(s.State), s.TransactionSeconds, s.StateSeconds, safeTerminalText(s.Started))
	if len(s.BlockedBy) > 0 {
		ids := make([]string, len(s.BlockedBy))
		for i, id := range s.BlockedBy {
			ids[i] = strconv.FormatInt(id, 10)
		}
		_, _ = fmt.Fprintf(out, "  blocked by: %s\n", strings.Join(ids, ", "))
	}
	if s.Protected != "" {
		_, _ = fmt.Fprintf(out, "  protected: %s\n", safeTerminalText(s.Protected))
	}
	if s.RollingBack {
		_, _ = fmt.Fprintln(out, "  rolling back")
	}
	if s.Statement != "" {
		_, _ = fmt.Fprintf(out, "  statement: %s\n", oneLine(s.Statement, 200))
	}
}

func runDatabasesSessionStop(prog, action string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	var started, statement string
	label := "databases sessions " + action
	usage := " <name> <pid> [--yes --started T] [flags]"
	if action == "cancel" {
		usage = " <name> <pid> [--yes --started T --statement ID] [flags]"
	}
	c, code, ok := parseDBAccess(prog, label, label+usage, args, 2, "a database name and a session id", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&yes, "yes", false, "do it; without it the session is only shown")
		fs.StringVar(&started, "started", "", "start time of the session as shown, so a reused id is never stopped")
		if action == "cancel" {
			fs.StringVar(&statement, "statement", "", "id of the statement as shown, so a later one is never cancelled")
		}
	})
	if !ok {
		return code
	}
	name := c.rest[0]
	pid, err := strconv.ParseInt(c.rest[1], 10, 64)
	if err != nil || pid <= 0 {
		return c.fail(newValidationError("the session id must be a positive number"))
	}
	if yes {
		if started == "" {
			return c.fail(newValidationError("--yes needs --started: run the command without --yes to get it"))
		}
		if action == "cancel" && statement == "" {
			return c.fail(newValidationError("--yes needs --statement: run the command without --yes to get it"))
		}
		return stopSession(c, prog, name, action, pid, started, statement)
	}
	res, err := c.client.GetDatabaseSessions(context.Background(), name)
	if err != nil {
		return c.fail(fmt.Errorf("sessions of database %q: %w", name, err))
	}
	for _, s := range res.Sessions {
		if s.ID == pid {
			return c.result(s, func() {
				printSession(stdout, s)
				if action == "cancel" && s.StatementID == "" {
					_, _ = fmt.Fprintln(stdout, "\nthis session runs no statement, so there is nothing to cancel")
					return
				}
				_, _ = fmt.Fprintf(stdout, "\nnothing was changed. To %s it:\n  %s databases sessions %s %s %d --yes --started %q", action, prog, action, name, pid, s.Started)
				if action == "cancel" {
					_, _ = fmt.Fprintf(stdout, " --statement %q", s.StatementID)
				}
				_, _ = fmt.Fprintln(stdout)
			})
		}
	}
	if res.Truncated {
		return c.fail(fmt.Errorf("session %d of database %q is not among the %d sessions listed: raise databases.sessions_max to see more", pid, name, len(res.Sessions)))
	}
	return c.fail(fmt.Errorf("session %d of database %q is already gone", pid, name))
}

func stopSession(c dbAccessCall, prog, name, action string, pid int64, started, statement string) int {
	res, err := c.client.StopDatabaseSession(context.Background(), name, action, pid, started, statement)
	if err != nil {
		return c.fail(fmt.Errorf("%s session %d of database %q: %w", action, pid, name, err))
	}
	return c.result(res, func() {
		_, _ = fmt.Fprintf(c.stdout, "%s sent to session %d (%s)\n", action, pid, sessionOwner(res.Session))
		if res.SameAppBlocking {
			_, _ = fmt.Fprintf(c.stdout, "%s is blocking again, check: %s databases unblock %s\n", sessionOwner(res.Session), prog, name)
		}
	})
}

// runDatabasesUnblock shows the root blocker and, confirmed with what was shown, ends it.
func runDatabasesUnblock(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	var pid int64
	var started string
	c, code, ok := parseDBAccess(prog, "databases unblock", "databases unblock <name> [--yes --session PID --started T] [flags]", args, 1, "a database name", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&yes, "yes", false, "end the shown session")
		fs.Int64Var(&pid, "session", 0, "id of the shown session")
		fs.StringVar(&started, "started", "", "start time of the shown session")
	})
	if !ok {
		return code
	}
	name := c.rest[0]
	if yes {
		if pid <= 0 || started == "" {
			return c.fail(newValidationError("--yes needs --session and --started: run the command without --yes to get them"))
		}
		return stopSession(c, prog, name, "end", pid, started, "")
	}
	res, err := c.client.GetDatabaseSessionDiagnosis(context.Background(), name)
	if err != nil {
		return c.fail(fmt.Errorf("diagnose database %q: %w", name, err))
	}
	return c.result(res, func() {
		_, _ = fmt.Fprintf(stdout, "%s\nnext: %s\n", safeTerminalText(res.Diagnosis.Summary), safeTerminalText(res.Diagnosis.NextStep))
		if root := res.Diagnosis.Root; root != nil {
			printSession(stdout, *root)
			if root.CanAct && res.MayAct {
				_, _ = fmt.Fprintf(stdout, "\nnothing was changed. To end it and roll its transaction back:\n  %s databases unblock %s --yes --session %d --started %q\n", prog, name, root.ID, root.Started)
			}
		}
		if res.PoolerSuggested {
			_, _ = fmt.Fprintf(stdout, "\nconnections are nearly full, consider: %s databases pooler enable %s\n", prog, name)
		}
		if res.Diagnosis.Status != "clear" && res.Diagnosis.Status != "unknown" && len(res.Timeouts) > 0 {
			_, _ = fmt.Fprintf(stdout, "to stop this returning: %s databases sessions timeouts %s\n", prog, name)
		}
	})
}

// sessionValues collects repeated name=value flags.
type sessionValues map[string]string

func (v sessionValues) String() string { return "" }

func (v sessionValues) Set(s string) error {
	name, value, ok := strings.Cut(s, "=")
	if !ok || name == "" {
		return fmt.Errorf("%q must look like name=value", s)
	}
	v[name] = value
	return nil
}

func timeoutCommand(prog, name string, changes []apiclient.DatabaseSessionTimeoutChange) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s databases sessions timeouts %s", prog, name)
	for _, ch := range changes {
		fmt.Fprintf(&b, " --set %s=%s --expect %s=%s", ch.Name, ch.New, ch.Name, ch.Old)
	}
	b.WriteString(" --yes")
	return b.String()
}

func shownValue(v string) string {
	if v == "" {
		return "default"
	}
	return safeTerminalText(v)
}

func runDatabasesSessionTimeouts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	set, expect := sessionValues{}, sessionValues{}
	c, code, ok := parseDBAccess(prog, "databases sessions timeouts", "databases sessions timeouts <name> [--set name=value --expect name=old --yes] [flags]", args, 1, "a database name", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.Var(set, "set", "new value as name=value, repeatable; an empty value restores the default")
		fs.Var(expect, "expect", "value shown before the change as name=value, repeatable")
		fs.BoolVar(&yes, "yes", false, "apply, which restarts the database")
	})
	if !ok {
		return code
	}
	name := c.rest[0]
	if yes {
		if len(set) == 0 {
			return c.fail(newValidationError("--yes needs --set and --expect: run the command without flags to get them"))
		}
		res, err := c.client.SetDatabaseSessionTimeouts(context.Background(), name, set, expect)
		if err != nil {
			return c.fail(fmt.Errorf("set timeouts of database %q: %w", name, err))
		}
		return c.result(res, func() {
			undo := make([]apiclient.DatabaseSessionTimeoutChange, len(res.Changes))
			for i, ch := range res.Changes {
				_, _ = fmt.Fprintf(stdout, "%s: %s -> %s\n", safeTerminalText(ch.Name), shownValue(ch.Old), shownValue(ch.New))
				undo[i] = apiclient.DatabaseSessionTimeoutChange{Name: ch.Name, Old: ch.New, New: ch.Old}
			}
			_, _ = fmt.Fprintf(stdout, "applied, the database is restarting. To undo:\n  %s\n", timeoutCommand(prog, name, undo))
		})
	}
	res, err := c.client.GetDatabaseSessionDiagnosis(context.Background(), name)
	if err != nil {
		return c.fail(fmt.Errorf("diagnose database %q: %w", name, err))
	}
	return c.result(res, func() {
		changes := []apiclient.DatabaseSessionTimeoutChange{}
		for _, t := range res.Timeouts {
			if t.Optional {
				_, _ = fmt.Fprintf(stdout, "%s: %s, optional. %s To add it: --set %s=%s --expect %s=%s\n",
					safeTerminalText(t.Name), shownValue(t.Current), safeTerminalText(t.Note),
					safeTerminalText(t.Name), safeTerminalText(t.Suggested), safeTerminalText(t.Name), safeTerminalText(t.Current))
				continue
			}
			_, _ = fmt.Fprintf(stdout, "%s: %s, suggested %s\n", safeTerminalText(t.Name), shownValue(t.Current), safeTerminalText(t.Suggested))
			if t.Current != t.Suggested {
				changes = append(changes, apiclient.DatabaseSessionTimeoutChange{Name: t.Name, Old: t.Current, New: t.Suggested})
			}
		}
		switch {
		case len(res.Timeouts) == 0:
			_, _ = fmt.Fprintln(stdout, "Levelrail does not run this database, so set its timeouts where it runs")
		case res.OtherStaged:
			_, _ = fmt.Fprintln(stdout, "other parameter changes are staged: apply or discard them first")
		case len(changes) > 0:
			_, _ = fmt.Fprintf(stdout, "\nnothing was changed. Applying restarts the database:\n  %s\n", timeoutCommand(prog, name, changes))
		}
	})
}

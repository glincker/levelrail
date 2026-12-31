package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// contextInfo is the local-only view of one saved profile; it never makes a network call.
type contextInfo struct {
	Name          string `json:"name"`
	Current       bool   `json:"current"`
	Protected     bool   `json:"protected"`
	APIURL        string `json:"apiUrl"`
	Host          string `json:"host"`
	ServerName    string `json:"serverName,omitempty"`
	ServerShortID string `json:"serverShortId,omitempty"`
	Team          string `json:"team,omitempty"`
	Project       string `json:"project,omitempty"`
}

func contextUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s context list [flags]                 list saved contexts, marking the current and protected ones
  %[1]s context show [name] [flags]          show the current (or named) context, its server and protection
  %[1]s context use <name> [flags]           switch the saved current context
  %[1]s context set <name> [--protect] [--api-url U] [--team T] [--project P]
                                             create or update a context, optionally mark it production
  %[1]s context unprotect <name> [--yes]     remove the production mark (asks first)

A context is a credentials profile. A protected context makes destructive verbs
(deploy, rollback, restart, rm, delete, restore, env set, unset and push) ask you to
type its name. Scripts pass --yes --context-confirm <name>. Nothing is protected
until you mark it, and no context command talks to the network.
`, prog)
}

func buildContextInfo(prog, name, current string, lookupEnv func(string) (string, bool)) contextInfo {
	creds, _ := readCredentialsFile(prog, name)
	sc, _ := apiclient.ReadContext(prog, name)
	apiURL := resolveAPIURL("", lookupEnv, prog, name)
	host := apiURL
	if u, err := url.Parse(apiURL); err == nil && u.Host != "" {
		host = u.Host
	}
	info := contextInfo{Name: name, Current: name == current, Protected: sc.Protected, APIURL: apiURL, Host: host, ServerName: creds.ServerName, Team: sc.Team, Project: sc.Project}
	if creds.InstanceID != "" {
		info.ServerShortID = apiclient.ShortInstanceID(creds.InstanceID)
	}
	return info
}

// activeContextLabel is the name a prompt or error can show, with "!" appended when the context is protected.
func activeContextLabel(prog string, lookupEnv func(string) (string, bool)) string {
	name := resolveProfile("", lookupEnv)
	if sc, _ := apiclient.ReadContext(prog, name); sc.Protected {
		return name + "!"
	}
	return name
}

func runContext(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, contextUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, contextUsage(prog))
		return exitOK
	case "list":
		return runContextList(prog, args[1:], stdout, stderr, lookupEnv)
	case "show":
		return runContextShow(prog, args[1:], stdout, stderr, lookupEnv)
	case "use":
		return runContextUse(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runContextSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "unprotect":
		return runContextUnprotect(prog, args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown context subcommand %q\n\n%s", prog, args[0], contextUsage(prog))
		return exitUsage
	}
}

// parseContextFlags parses the shared output flags; ok is false when the caller should return code.
func parseContextFlags(prog, label string, args []string, stderr io.Writer, extra func(*flag.FlagSet)) (fs *flag.FlagSet, jsonOut bool, of outputFlags, code int, ok bool) {
	fs, j, outputFlag, queryFlag := configFlagSet(prog, "context "+label, stderr, contextUsage(prog))
	if extra != nil {
		extra(fs)
	}
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return fs, false, of, exitOK, false
		}
		return fs, false, of, exitUsage, false
	}
	format, err := resolveOutputFormat(*j, *outputFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, err)
		return fs, false, of, exitValidation, false
	}
	return fs, *j, outputFlags{format, *queryFlag}, exitOK, true
}

func renderContext(stdout, stderr io.Writer, of outputFlags, data any, text func()) int {
	if err := renderResult(stdout, of.Format, of.Query, data, text); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runContextList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	_, jsonOut, of, code, ok := parseContextFlags(prog, "list", args, stderr, nil)
	if !ok {
		return code
	}
	profiles, err := listProfiles(prog)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list contexts: %w", err))
	}
	current := resolveProfile("", lookupEnv)
	rows := make([]contextInfo, 0, len(profiles))
	for _, p := range profiles {
		rows = append(rows, buildContextInfo(prog, p.Name, current, lookupEnv))
	}
	return renderContext(stdout, stderr, of, rows, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "CURRENT\tNAME\tPROTECTED\tSERVER\tTEAM\tPROJECT")
		for _, r := range rows {
			mark, prot := "", ""
			if r.Current {
				mark = "*"
			}
			if r.Protected {
				prot = "yes"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", mark, r.Name, prot, r.Host, r.Team, r.Project)
		}
		_ = tw.Flush()
	})
}

func printContextInfo(stdout io.Writer, info contextInfo) {
	_, _ = fmt.Fprintf(stdout, "context:   %s\nprotected: %t\nserver:    %s\n", info.Name, info.Protected, info.Host)
	if info.ServerShortID != "" {
		_, _ = fmt.Fprintf(stdout, "server id: %s (%s)\n", info.ServerShortID, info.ServerName)
	}
	if info.Team != "" || info.Project != "" {
		_, _ = fmt.Fprintf(stdout, "scope:     %s %s\n", info.Team, info.Project)
	}
}

func runContextShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, _, of, code, ok := parseContextFlags(prog, "show", args, stderr, nil)
	if !ok {
		return code
	}
	current := resolveProfile("", lookupEnv)
	name := current
	if fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	info := buildContextInfo(prog, name, current, lookupEnv)
	return renderContext(stdout, stderr, of, info, func() { printContextInfo(stdout, info) })
}

func runContextUse(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, jsonOut, of, code, ok := parseContextFlags(prog, "use", args, stderr, nil)
	if !ok {
		return code
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, contextUsage(prog))
		return exitUsage
	}
	name := fs.Arg(0)
	exists, err := profileExists(prog, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list contexts: %w", err))
	}
	if !exists && name != defaultProfile {
		return reportError(stdout, stderr, jsonOut, newValidationError("no context %q, run \"%s context list\" to list them", name, prog))
	}
	if err := writeCurrentContext(prog, name); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	info := buildContextInfo(prog, name, name, lookupEnv)
	return renderContext(stdout, stderr, of, info, func() {
		_, _ = fmt.Fprintf(stdout, "Switched to context %q.\n", name)
		printContextInfo(stdout, info)
	})
}

func runContextSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var protect *bool
	var apiURL, team, project *string
	fs, jsonOut, of, code, ok := parseContextFlags(prog, "set", args, stderr, func(fs *flag.FlagSet) {
		protect = fs.Bool("protect", false, "mark this context as production")
		apiURL = fs.String("api-url", "", "control plane URL for a new context")
		team = fs.String("team", "", "default team")
		project = fs.String("project", "", "default project")
	})
	if !ok {
		return code
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, contextUsage(prog))
		return exitUsage
	}
	name := fs.Arg(0)
	var pass []string
	for k, v := range map[string]string{"--api-url": *apiURL, "--team": *team, "--project": *project} {
		if v != "" {
			pass = append(pass, k, v)
		}
	}
	if len(pass) > 0 {
		if c := runConfigSetContext(prog, append([]string{name}, pass...), io.Discard, stderr); c != exitOK {
			return c
		}
	}
	exists, err := profileExists(prog, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list contexts: %w", err))
	}
	if !exists {
		return reportError(stdout, stderr, jsonOut, newValidationError("context %q does not exist: create it with --api-url", name))
	}
	if *protect {
		if err := setContextProtected(prog, name, true); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	info := buildContextInfo(prog, name, resolveProfile("", lookupEnv), lookupEnv)
	return renderContext(stdout, stderr, of, info, func() { _, _ = fmt.Fprintf(stdout, "Context %q saved.\n", name) })
}

func runContextUnprotect(prog string, args []string, stdout, stderr io.Writer) int {
	var yes *bool
	fs, jsonOut, of, code, ok := parseContextFlags(prog, "unprotect", args, stderr, func(fs *flag.FlagSet) {
		yes = fs.Bool("yes", false, "remove the mark without asking")
	})
	if !ok {
		return code
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, contextUsage(prog))
		return exitUsage
	}
	name := fs.Arg(0)
	sc, err := apiclient.ReadContext(prog, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	// Without a terminal this fails, so a script cannot drop the mark by accident.
	if sc.Protected {
		if err := confirmAction(stdinSource, stderr, fmt.Sprintf("Remove the production mark from %q", name), *yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	if err := setContextProtected(prog, name, false); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	return renderContext(stdout, stderr, of, map[string]any{"context": name, "protected": false}, func() {
		_, _ = fmt.Fprintf(stdout, "Context %q is no longer protected.\n", name)
	})
}

func setContextProtected(prog, name string, on bool) error {
	sc, err := apiclient.ReadContext(prog, name)
	if err != nil {
		return err
	}
	sc.Protected = on
	return apiclient.WriteContext(prog, name, sc)
}

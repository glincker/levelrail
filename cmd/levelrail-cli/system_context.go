package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSystemContext implements "system context", a read-only summary of what the token can see.
func runSystemContext(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4d35893bca3e
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system context", "print the result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s system context\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetServerContext(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("server context: %w", err))
	}
	return finishRender(stdout, stderr, of, res, func() { printServerContext(stdout, res) })
}

func printServerContext(w io.Writer, c apiclient.ServerContext) {
	_, _ = fmt.Fprintf(w, "caller: %s (%s)\n", c.Caller.Kind, strings.Join(c.Caller.Abilities, ", "))
	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		_, _ = fmt.Fprintf(w, "\n%s:\n  %s\n", title, strings.Join(lines, "\n  "))
	}
	section("projects", contextLines(c.Projects, func(p apiclient.ServerContextProject) string { return p.Name }))
	section("apps", contextLines(c.Apps, func(a apiclient.ServerContextApp) string {
		return joinSet(a.Name, a.Project, a.LastDeployAt)
	}))
	section("databases", contextLines(c.Databases, func(d apiclient.ServerContextDatabase) string {
		return joinSet(d.Name, d.Engine, d.Project, "backup "+d.Backup)
	}))
	section("domains", contextLines(c.Domains, func(d apiclient.ServerContextDomain) string { return joinSet(d.Domain, d.App) }))
	section("servers", contextLines(c.Servers, func(s apiclient.ServerContextServer) string { return joinSet(s.Name, s.Status) }))
	section("problems", contextLines(c.Problems, func(p apiclient.ServerContextProblem) string {
		return joinSet(p.Severity, p.Subject, p.Title)
	}))
	section("freezes", contextLines(c.Freezes, func(f apiclient.ServerContextFreeze) string {
		active := ""
		if f.Active {
			active = "active"
		}
		return joinSet(f.Name, f.Scope, active, f.Until)
	}))
	section("incidents", contextLines(c.Incident, func(i apiclient.ServerContextIncident) string {
		return joinSet(i.State, i.Impact, i.Title)
	}))
	var omitted []string
	for _, k := range slices.Sorted(maps.Keys(c.Omitted)) {
		omitted = append(omitted, fmt.Sprintf("%s: %d", k, c.Omitted[k]))
	}
	section("omitted", omitted)
	section("unavailable", c.Unavailable)
}

func contextLines[T any](in []T, line func(T) string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, line(v))
	}
	return out
}

func joinSet(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "  ")
}

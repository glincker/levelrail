package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// trackingKeyEnv keeps the server's API key off the command line in scripts.
const trackingKeyEnv = "APP_TRACKING_API_KEY" //nolint:gosec // a variable name, not a credential

func appsTrackingUsage(prog string) string {
	// ref: 85758dd11ec6
	return fmt.Sprintf(`Usage:
  %[1]s apps tracking connections [flags]                    servers connected to this instance (root)
  %[1]s apps tracking connect <provider> --key-stdin [flags]  connect sentry, glitchtip, posthog or grafana (root)
  %[1]s apps tracking recheck <connection> [flags]           check that a stored key still works (root)
  %[1]s apps tracking projects <connection> [flags]          projects the key can see (root)
  %[1]s apps tracking disconnect <connection> [flags]        forget a server no app uses (root)
  %[1]s apps tracking status <app> [--deploy ID] [flags]     links, reported deploys and new errors after each
  %[1]s apps tracking attach <app> <connection> [--project SLUG] [flags]
                                                             create or pick a project and set its variables on the app
  %[1]s apps tracking test <app> [flags]                     send one test event into the app's project
  %[1]s apps tracking detach <app> [--connection NAME] [flags]  unlink the app; the project and its data stay

A connection is named by its name or id. The API key is read from the first
line of stdin with --key-stdin, or from %[2]s.
`, prog, trackingKeyEnv)
}

type trackingFlags struct {
	keyStdin, shared                                     bool
	name, url, org, team, deploy, project, connectionRef string
}

// runAppsTracking dispatches "apps tracking <verb>".
func runAppsTracking(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsTrackingUsage(prog))
		return exitUsage
	}
	needs := map[string][]string{
		"connections": nil, "connect": {"provider"}, "recheck": {"connection"}, "projects": {"connection"}, "disconnect": {"connection"},
		"status": {"app name"}, "attach": {"app name", "connection"}, "test": {"app name"}, "detach": {"app name"},
	}
	verb := args[0]
	if verb == "-h" || verb == "--help" || verb == "help" {
		_, _ = fmt.Fprint(stdout, appsTrackingUsage(prog))
		return exitOK
	}
	want, known := needs[verb]
	if !known {
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps tracking subcommand %q\n\n%s", prog, verb, appsTrackingUsage(prog))
		return exitUsage
	}
	label := "apps tracking " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var f trackingFlags
	switch verb {
	case "connect":
		fs.BoolVar(&f.keyStdin, "key-stdin", false, "read the server's API key from the first line of stdin")
		fs.BoolVar(&f.shared, "shared", false, "let app owners who are not instance admins attach with this connection")
		fs.StringVar(&f.name, "name", "", "name of the connection (default: the provider)")
		fs.StringVar(&f.url, "url", "", "server address (default: the provider's cloud)")
		fs.StringVar(&f.org, "org", "", "organization slug, needed when the key sees more than one")
		fs.StringVar(&f.team, "team", "", "team slug new projects go to (default: the first team)")
	case "status":
		fs.StringVar(&f.deploy, "deploy", "", "show only this deploy id")
	case "attach":
		fs.StringVar(&f.project, "project", "", "existing project slug or id (root); empty creates one named after the app")
	case "test", "detach":
		fs.StringVar(&f.connectionRef, "connection", "", "which connection, when the app is attached to more than one")
	}
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, appsTrackingUsage(prog))
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != len(want) {
		_, _ = fmt.Fprintf(stderr, "%s: %s needs %s\n", prog, label, needsText(want))
		return exitUsage
	}
	run := trackingRun{client: apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), args: fs.Args(), flags: f}
	if verb == "connect" {
		key, err := readTrackingKey(f.keyStdin, stdin, lookupEnv)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
			return exitUsage
		}
		run.key = key
	}
	value, human, err := run.do(context.Background(), verb)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if code := writeScheduledTaskResult(stdout, stderr, of, value, func() { human(stdout) }); code != exitOK {
		return code
	}
	return trackingExitCode(value)
}

func needsText(want []string) string {
	if len(want) == 0 {
		return "no arguments"
	}
	return "exactly: " + strings.Join(want, ", ")
}

// trackingExitCode lets a script see a check that ran but found a problem.
func trackingExitCode(value any) int {
	switch v := value.(type) {
	case apiclient.TrackingConnection:
		if v.LastError != "" {
			return exitCheckFailed
		}
	case apiclient.AppTrackingLink:
		if v.EventError != "" {
			return exitCheckFailed
		}
	}
	return exitOK
}

func readTrackingKey(fromStdin bool, stdin io.Reader, lookupEnv func(string) (string, bool)) (string, error) {
	if fromStdin {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("read key from stdin: %w", err)
		}
		if line = strings.TrimSpace(line); line == "" {
			return "", errors.New("--key-stdin got no key on stdin")
		}
		return line, nil
	}
	if v, _ := lookupEnv(trackingKeyEnv); strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v), nil
	}
	return "", fmt.Errorf("pass the server's API key with --key-stdin or %s", trackingKeyEnv)
}

type trackingRun struct {
	client *apiclient.Client
	args   []string
	flags  trackingFlags
	key    string
}

type trackingDone struct {
	OK bool `json:"ok"`
}

func (t trackingRun) do(ctx context.Context, verb string) (any, func(io.Writer), error) {
	say := func(format string, args ...any) func(io.Writer) {
		return func(w io.Writer) { _, _ = fmt.Fprintf(w, format, args...) }
	}
	switch verb {
	case "connections":
		res, err := t.client.ListTrackingConnections(ctx)
		return res, func(w io.Writer) { printTrackingConnections(w, res) }, err
	case "connect":
		res, err := t.client.CreateTrackingConnection(ctx, apiclient.CreateTrackingConnectionRequest{
			Name: t.flags.name, Provider: t.args[0], BaseURL: t.flags.url, Org: t.flags.org, Team: t.flags.team, APIKey: t.key, Shared: t.flags.shared,
		})
		return res, say("connected %q to %s\n", res.Name, sanitizeServerText(res.BaseURL)), err
	case "recheck", "projects", "disconnect":
		id, err := t.connectionID(ctx, t.args[0])
		if err != nil {
			return nil, nil, err
		}
		return t.onConnection(ctx, verb, id, say)
	case "status":
		res, err := t.client.GetAppTracking(ctx, t.args[0], t.flags.deploy)
		return res, func(w io.Writer) { printAppTracking(w, res) }, err
	case "attach":
		id, err := t.choiceID(ctx, t.args[0], t.args[1])
		if err != nil {
			return nil, nil, err
		}
		res, err := t.client.AttachAppTracking(ctx, t.args[0], apiclient.AttachAppTrackingRequest{ConnectionID: id, Project: t.flags.project})
		if res.SendsEvents {
			return res, say("attached to %s project %q; its variables apply at the next deploy\n", res.ProviderName, sanitizeServerText(res.ProjectName)), err
		}
		return res, say("attached to %s; every deploy is recorded there from now on\n", res.ProviderName), err
	}
	link, err := t.link(ctx, t.args[0])
	if err != nil {
		return nil, nil, err
	}
	if verb == "detach" {
		return trackingDone{OK: true}, say("detached from %s; its variables go away at the next deploy\n", link.ProviderName), t.client.DetachAppTracking(ctx, t.args[0], link.ID)
	}
	res, err := t.client.TestAppTracking(ctx, t.args[0], link.ID)
	if res.EventError != "" {
		return res, say("the test event did not arrive: %s\n", sanitizeServerText(res.EventError)), err
	}
	return res, say("test event delivered: %s\n", sanitizeServerText(res.ProjectURL)), err
}

func (t trackingRun) onConnection(ctx context.Context, verb, id string, say func(string, ...any) func(io.Writer)) (any, func(io.Writer), error) {
	switch verb {
	case "recheck":
		res, err := t.client.TestTrackingConnection(ctx, id)
		if res.LastError != "" {
			return res, say("the check failed: %s\n", sanitizeServerText(res.LastError)), err
		}
		return res, say("the key works\n"), err
	case "projects":
		res, err := t.client.ListTrackingProjects(ctx, id)
		return res, func(w io.Writer) {
			for _, p := range res.Projects {
				_, _ = fmt.Fprintf(w, "%s  %s\n", sanitizeServerText(p.Slug), sanitizeServerText(p.Name))
			}
		}, err
	}
	return trackingDone{OK: true}, say("disconnected\n"), t.client.DeleteTrackingConnection(ctx, id)
}

func (t trackingRun) connectionID(ctx context.Context, ref string) (string, error) {
	list, err := t.client.ListTrackingConnections(ctx)
	if err != nil {
		return "", err
	}
	for _, c := range list.Connections {
		if c.ID == ref || c.Name == ref {
			return c.ID, nil
		}
	}
	return "", newValidationError("no connection named %q; see \"apps tracking connections\"", ref)
}

// choiceID resolves a name through the app's own list, which a caller without root can read.
func (t trackingRun) choiceID(ctx context.Context, app, ref string) (string, error) {
	res, err := t.client.GetAppTracking(ctx, app, "")
	if err != nil {
		return "", err
	}
	for _, c := range res.Connections {
		if c.ID == ref || c.Name == ref {
			return c.ID, nil
		}
	}
	return "", newValidationError("no connection named %q is free for app %q: it may be attached already, or not shared with app owners", ref, app)
}

func (t trackingRun) link(ctx context.Context, app string) (apiclient.AppTrackingLink, error) {
	res, err := t.client.GetAppTracking(ctx, app, "")
	if err != nil {
		return apiclient.AppTrackingLink{}, err
	}
	var found []apiclient.AppTrackingLink
	for _, l := range res.Links {
		if t.flags.connectionRef == "" || l.Connection == t.flags.connectionRef || l.ID == t.flags.connectionRef {
			found = append(found, l)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return apiclient.AppTrackingLink{}, newValidationError("app %q has no matching link", app)
	}
	return apiclient.AppTrackingLink{}, newValidationError("app %q has several links: name one with --connection", app)
}

func printTrackingConnections(w io.Writer, res apiclient.TrackingConnections) {
	if len(res.Connections) == 0 {
		_, _ = fmt.Fprintln(w, "no servers connected")
	} else {
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "NAME\tPROVIDER\tADDRESS\tSHARED\tAPPS\tLAST CHECK")
		for _, c := range res.Connections {
			check := "ok"
			if c.LastError != "" {
				check = sanitizeServerText(c.LastError)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%d\t%s\n", c.Name, c.Provider, sanitizeServerText(c.BaseURL), c.Shared, len(c.Apps), check)
		}
		_ = tw.Flush()
	}
	for _, s := range res.Suggestions {
		_, _ = fmt.Fprintf(w, "app %q runs %s here: connect it with \"apps tracking connect %s --url %s --key-stdin\"\n", s.App, s.Provider, s.Provider, s.BaseURL)
	}
}

func printAppTracking(w io.Writer, res apiclient.AppTracking) {
	if len(res.Links) == 0 {
		_, _ = fmt.Fprintln(w, "not attached to any error tracking or analytics server")
	}
	for _, l := range res.Links {
		_, _ = fmt.Fprintf(w, "%s (%s) %s %s\n", l.ProviderName, l.Connection, sanitizeServerText(l.ProjectName), sanitizeServerText(l.ProjectURL))
		if l.EventError != "" {
			_, _ = fmt.Fprintf(w, "  test event failed: %s\n", sanitizeServerText(l.EventError))
		}
		for _, r := range l.Releases {
			detail := "new errors not known"
			if r.NewErrors != nil {
				detail = fmt.Sprintf("%d new errors", *r.NewErrors)
			}
			if r.Error != "" {
				detail = sanitizeServerText(r.Error)
			}
			_, _ = fmt.Fprintf(w, "  %s  %-6s  %s\n", r.DeployID, r.Status, detail)
		}
	}
	for _, c := range res.Connections {
		_, _ = fmt.Fprintf(w, "can attach: %s (%s)\n", c.Name, c.ProviderName)
	}
}

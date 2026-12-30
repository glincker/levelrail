package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// apps connect, disconnect and connections are the CLI counterpart of the /api/v1/apps/{name}/connections routes.

// runAppsConnect dispatches "apps connect <app> <database> [flags]":
// POST /api/v1/apps/{name}/connections.
func runAppsConnect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps connect", "print the resulting connection as JSON to stdout and nothing else", stderr)
	var field, envVar string
	var apply bool
	fs.BoolVar(&apply, "apply", false, "restart the app now so it gets the connection")
	fs.StringVar(&field, "field", "", "database field to resolve: url, host, port, username, password, database (default \"url\")")
	fs.StringVar(&envVar, "env-var", "", "env var name to inject (default derived from the database name and field, e.g. MAIN_DATABASE_URL)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps connect <app> <database> [--field FIELD] [--env-var NAME] [--apply] [flags]\n\nConnects <app> to an already-created managed database, injecting its\nresolved connection value as an env var at the app's next container\nstart. The database may be on a different node: it resolves to the\nmesh's own DNS name when mesh networking is configured, a plain Docker\ncontainer name otherwise (see \"apps connections list\").\n\nFlags:\n", prog))

	cmd := twoArgCmd{prog: prog, cmdLabel: "apps connect", argsLabel: "an app name and a database name"}
	client, appName, dbName, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, cmd, lookupEnv)
	if !ok {
		return exitCode
	}

	result, err := client.CreateAppConnection(context.Background(), appName, createAppConnectionRequest{
		Database: dbName,
		Field:    field,
		EnvVar:   envVar,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("connect app %q to database %q: %w", appName, dbName, err))
	}

	out := struct {
		apiclient.AppConnectionResource
		Applied bool `json:"applied"`
	}{AppConnectionResource: result}
	applied, code, note := attachFollowUp(context.Background(), client, prog, appName, apply, stderr)
	out.Applied = applied
	if rc := writeResult(stdout, stderr, of, out, func() {
		printAppConnectionHuman(stdout, result)
		note(stdout)
	}); rc != exitOK {
		return rc
	}
	return code
}

// runAppsDisconnect dispatches "apps disconnect <app> <env-var> [flags]":
// DELETE /api/v1/apps/{name}/connections/{env_var}.
func runAppsDisconnect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps disconnect", "print {\"disconnected\": true} as JSON to stdout on success and nothing else", stderr)
	var apply bool
	fs.BoolVar(&apply, "apply", false, "restart the app now so it drops the connection")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps disconnect <app> <env-var> [--apply] [flags]\n\nRemoves one database connection from <app> by its env var name, as\nshown by \"apps connections list\". Idempotent: disconnecting an env var\nthat was never connected is not an error.\n\nFlags:\n", prog))

	cmd := twoArgCmd{prog: prog, cmdLabel: "apps disconnect", argsLabel: "an app name and an env var name"}
	client, appName, envVar, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, cmd, lookupEnv)
	if !ok {
		return exitCode
	}

	if err := client.DeleteAppConnection(context.Background(), appName, envVar); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("disconnect %q from app %q: %w", envVar, appName, err))
	}

	applied, code, note := attachFollowUp(context.Background(), client, prog, appName, apply, stderr)
	if rc := writeResult(stdout, stderr, of, map[string]bool{"disconnected": true, "applied": applied}, func() {
		_, _ = fmt.Fprintf(stdout, "%q disconnected from app %q\n", envVar, appName)
		note(stdout)
	}); rc != exitOK {
		return rc
	}
	return code
}

// runAppsConnections dispatches "apps connections <verb> [flags]" to one
// of list/suggest.
func runAppsConnections(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsConnectionsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsConnectionsUsage(prog))
		return exitOK
	case "list":
		return runAppsConnectionsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "suggest":
		return runAppsConnectionsSuggest(prog, args[1:], stdout, stderr, lookupEnv)
	case "test":
		return runAppsConnectionsTest(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps connections subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsConnectionsUsage(prog))
		return exitUsage
	}
}

func appsConnectionsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps connections list <app> [flags]      list an app's current database connections
  %[1]s apps connections suggest <app> [flags]   list managed databases this app could connect to
  %[1]s apps connections test <app> <env-var>    log in to the database from the app's network

See "%[1]s apps connect" and "%[1]s apps disconnect" to add or remove a
connection.

Run "%[1]s apps connections <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsConnectionsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps connections list", "print the connections as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps connections list <app> [flags]\n\nFlags:\n", prog))

	client, appName, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps connections list", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	connections, err := client.ListAppConnections(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list connections for app %q: %w", appName, err))
	}

	return writeResult(stdout, stderr, of, connections, func() { printAppConnectionsHuman(stdout, prog, appName, connections) })
}

func runAppsConnectionsSuggest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps connections suggest", "print the candidate databases as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps connections suggest <app> [flags]\n\nFlags:\n", prog))

	client, appName, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps connections suggest", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	candidates, err := client.ListConnectableDatabases(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list connectable databases for app %q: %w", appName, err))
	}

	return writeResult(stdout, stderr, of, candidates, func() { printConnectableDatabasesHuman(stdout, prog, candidates) })
}

func printAppConnectionHuman(out io.Writer, r appConnectionResource) {
	_, _ = fmt.Fprintf(out, "env_var:       %s\n", r.EnvVar)
	_, _ = fmt.Fprintf(out, "database_name: %s\n", r.DatabaseName)
	_, _ = fmt.Fprintf(out, "field:         %s\n", r.Field)
	_, _ = fmt.Fprintf(out, "host:          %s (mesh_dns=%v cross_node=%v)\n", r.Host, r.MeshDNS, r.CrossNode)
}

func printAppConnectionsHuman(out io.Writer, prog, app string, connections []appConnectionResource) {
	if len(connections) == 0 {
		_, _ = fmt.Fprintf(out, "no database connections\nsee what can be connected: %[1]s apps connections suggest %[2]s\nthen: %[1]s apps connect %[2]s DATABASE\n", prog, app)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ENV_VAR\tDATABASE\tFIELD\tHOST\tMESH_DNS\tCROSS_NODE")
	for _, c := range connections {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\t%v\n", c.EnvVar, c.DatabaseName, c.Field, c.Host, c.MeshDNS, c.CrossNode)
	}
	_ = tw.Flush()
}

func printConnectableDatabasesHuman(out io.Writer, prog string, candidates []connectableDatabaseResource) {
	if len(candidates) == 0 {
		_, _ = fmt.Fprintf(out, "no managed databases to connect to\ncreate one: %s databases create --interactive\n", prog)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tENGINE\tCROSS_NODE\tALREADY_CONNECTED\tCONNECTED_ENV_VARS")
	for _, d := range candidates {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%v\t%v\t%s\n", d.Name, d.Engine, d.CrossNode, d.AlreadyConnected, strings.Join(d.ConnectedEnvVars, ","))
	}
	_ = tw.Flush()
}

func runAppsConnectionsTest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps connections test", "print the test result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps connections test <app> <env-var> [flags]\n\nLogs in to the connected database from the app's own network and names\nwhat failed: dns, network, password or tls.\n\nFlags:\n", prog))
	cmd := twoArgCmd{prog: prog, cmdLabel: "apps connections test", argsLabel: "an app name and an env var name"}
	client, appName, envVar, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, cmd, lookupEnv)
	if !ok {
		return exitCode
	}
	result, err := client.CheckAppConnection(context.Background(), appName, envVar)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("test %q of app %q: %w", envVar, appName, err))
	}
	return writeResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "database: %s\nresult:   %s (%d ms)\n", result.Database, result.Result, result.LatencyMs)
		if result.Detail != "" {
			_, _ = fmt.Fprintf(stdout, "detail:   %s\n", result.Detail)
		}
	})
}

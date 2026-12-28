package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const fromSqliteUsage = `usage: %[1]s databases from-sqlite APP [--json]                                              show the move's state
       %[1]s databases from-sqlite APP --volume V --list                                     list database files in a volume
       %[1]s databases from-sqlite APP --volume V --path FILE --plan                         show what would be created
       %[1]s databases from-sqlite APP --volume V --path FILE --database DB --rehearse       copy into an empty Postgres
       %[1]s databases from-sqlite APP --switch [--stop-app] [--env DATABASE_URL] --confirm APP copy again and point the app at it
       %[1]s databases from-sqlite APP --undo --confirm APP                                  point the app back at the file
`

// runDatabasesFromSqlite implements "databases from-sqlite".
func runDatabasesFromSqlite(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 9aeddea97295
	var f dataFlags
	fs := flag.NewFlagSet(prog+" databases from-sqlite", flag.ContinueOnError)
	fs.SetOutput(stderr)
	f.register(fs)
	var req apiclient.SqliteMoveRequest
	fs.StringVar(&req.Volume, "volume", "", "app volume holding the file")
	fs.StringVar(&req.Path, "path", "", "file path inside the volume")
	fs.StringVar(&req.Database, "database", "", "empty managed Postgres database")
	fs.StringVar(&req.EnvVar, "env", "", "variable to point at Postgres, default DATABASE_URL")
	fs.StringVar(&req.Confirm, "confirm", "", "repeat the app name to switch or undo")
	fs.BoolVar(&req.StopApp, "stop-app", false, "with --switch, stop a running app for the copy and start it again")
	list := fs.Bool("list", false, "list database files")
	plan := fs.Bool("plan", false, "show the plan")
	rehearse := fs.Bool("rehearse", false, "copy into the database, leaving the app as it is")
	doSwitch := fs.Bool("switch", false, "copy again and switch the app")
	undo := fs.Bool("undo", false, "switch the app back")
	pos, code, ok := parseInterspersed(fs, args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		_, _ = fmt.Fprintf(stderr, fromSqliteUsage, prog)
		return exitUsage
	}
	app, ctx := pos[0], context.Background()
	client := apiClientFromFlags(prog, f.apiURL, "", f.profile, lookupEnv)
	fail := func(err error) int {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("sqlite move of %q: %w", app, err))
	}
	state := func(m apiclient.SqliteMove, err error) int {
		if err != nil {
			return fail(err)
		}
		return renderExternal(stdout, stderr, f.jsonOut, m, func() {
			_, _ = fmt.Fprintf(stdout, "phase: %s\n", m.Phase)
			if m.Detail != "" {
				_, _ = fmt.Fprintf(stdout, "detail: %s\n", safeTerminalText(m.Detail))
			}
		}, false)
	}
	switch {
	case *list:
		files, err := client.ListSqliteFiles(ctx, app, req.Volume)
		if err != nil {
			return fail(err)
		}
		return renderExternal(stdout, stderr, f.jsonOut, files, func() {
			for _, name := range files {
				_, _ = fmt.Fprintln(stdout, safeTerminalText(name))
			}
		}, false)
	case *plan:
		out, err := client.PlanSqliteMove(ctx, app, req)
		if err != nil {
			return fail(err)
		}
		return renderExternal(stdout, stderr, f.jsonOut, out, func() { printSqlitePlan(stdout, out) }, false)
	case *rehearse:
		return state(client.RunSqliteMove(ctx, app, "rehearse", req))
	case *doSwitch:
		return state(client.RunSqliteMove(ctx, app, "switch", req))
	case *undo:
		return state(client.RunSqliteMove(ctx, app, "undo", req))
	}
	return state(client.GetSqliteMove(ctx, app))
}

func printSqlitePlan(w io.Writer, raw json.RawMessage) {
	var p struct {
		Tables []struct {
			Name    string `json:"name"`
			Rows    int64  `json:"rows"`
			Columns []struct {
				Name string `json:"name"`
				Type string `json:"postgres_type"`
			} `json:"columns"`
		} `json:"tables"`
		Warnings    []string `json:"warnings"`
		LeftoverSQL string   `json:"leftover_sql"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		_, _ = fmt.Fprintln(w, safeTerminalText(string(raw)))
		return
	}
	for _, t := range p.Tables {
		_, _ = fmt.Fprintf(w, "%s (%d rows)\n", safeTerminalText(t.Name), t.Rows)
		for _, c := range t.Columns {
			_, _ = fmt.Fprintf(w, "  %s %s\n", safeTerminalText(c.Name), c.Type)
		}
	}
	for _, warning := range p.Warnings {
		_, _ = fmt.Fprintf(w, "warning: %s\n", safeTerminalText(warning))
	}
	if p.LeftoverSQL != "" {
		_, _ = fmt.Fprintln(w)
		for _, line := range strings.Split(strings.TrimRight(p.LeftoverSQL, "\n"), "\n") {
			_, _ = fmt.Fprintln(w, safeTerminalText(line))
		}
	}
}

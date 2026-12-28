package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runDatabasesIndexFix(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8d8b864fb208
	var req apiclient.IndexFixRequest
	var undo string
	usage := func(p string) string {
		return fmt.Sprintf("Usage:\n  %s databases index-fix <name> [--drop <index> | --add --table <t> --constraint <c> | --undo <id>] [--schema public] [flags]\n\nWith no change flag, lists earlier index changes.\n%s", p, commonFlagsHelp)
	}
	return runAPICmd(prog, apiCmd{label: "databases index-fix", usage: usage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&req.Schema, "schema", "public", "schema of the index or table")
			fs.StringVar(&req.Index, "drop", "", "index to drop")
			fs.StringVar(&req.Table, "table", "", "table of the foreign key")
			fs.StringVar(&req.Constraint, "constraint", "", "foreign key that needs an index")
			fs.StringVar(&undo, "undo", "", "id of a change to undo")
			fs.BoolFunc("add", "add an index for a foreign key", func(string) error { req.Action = "create"; return nil })
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if req.Index != "" {
				req.Action = "drop"
			}
			var fix apiclient.IndexFix
			var err error
			switch {
			case undo != "":
				fix, err = c.UndoIndexFix(ctx, pos[0], undo)
			case req.Action != "":
				fix, err = c.StartIndexFix(ctx, pos[0], req)
			default:
				list, lerr := c.ListIndexFixes(ctx, pos[0])
				if lerr != nil {
					return nil, nil, lerr
				}
				return list, func(w io.Writer) {
					for _, f := range list.Fixes {
						_, _ = fmt.Fprintf(w, "%s  %-6s %s.%s  %s %s\n", f.ID, f.Action, f.Schema, f.Index, f.State, f.Error)
					}
				}, nil
			}
			if err != nil {
				return nil, nil, err
			}
			return fix, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%s %s.%s started, id %s\n", fix.Action, fix.Schema, fix.Index, fix.ID)
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

func runAppsVolumesSqlite(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 41683334bd87
	var use string
	var preview bool
	usage := func(p string) string {
		return fmt.Sprintf("Usage:\n  %s apps volumes sqlite <app> <volume> [--use PATH [--preview]] [flags]\n%s", p, commonFlagsHelp)
	}
	return runAPICmd(prog, apiCmd{label: "apps volumes sqlite", usage: usage, args: 2,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&use, "use", "", "copy this database with SQLite's own backup on the existing schedule")
			fs.BoolVar(&preview, "preview", false, "with --use, show the change only")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if use != "" {
				got, err := c.ApplyVolumeSqlite(ctx, pos[0], pos[1], use, preview)
				if err != nil {
					return nil, nil, err
				}
				return got, func(w io.Writer) {
					state := "saved"
					if !got.Applied {
						state = "preview, not saved"
					}
					_, _ = fmt.Fprintf(w, "sqlite path %q on schedule %q: %s\n", got.Path, got.Schedule, state)
				}, nil
			}
			got, err := c.DetectVolumeSqlite(ctx, pos[0], pos[1])
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				if len(got.Files) == 0 {
					_, _ = fmt.Fprintln(w, "no SQLite databases found")
				}
				for _, f := range got.Files {
					mark := ""
					if f.Path == got.SqlitePath {
						mark = "  (backed up safely)"
					}
					_, _ = fmt.Fprintf(w, "%s  %d bytes%s\n", f.Path, f.Size, mark)
				}
				if got.Truncated {
					_, _ = fmt.Fprintln(w, "the scan stopped early, there may be more")
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}

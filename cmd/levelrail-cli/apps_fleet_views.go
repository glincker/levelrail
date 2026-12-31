package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"text/tabwriter"
	"time"
)

func appsSleepOverviewCommand() apiCmd {
	// ref: ba30615f2619
	return apiCmd{
		label: "apps sleep overview",
		usage: func(prog string) string {
			return fmt.Sprintf("Usage: %s apps sleep overview [flags]\n\nEvery app with sleep on or that could, with eligibility and blockers, from one request.\n", prog)
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			res, err := c.GetAppsSleepOverview(ctx)
			return res, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%d enabled, %d asleep, %d eligible\n", res.Enabled, res.Sleeping, res.Eligible)
				tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "APP\tSTATE\tIDLE MIN\tBLOCKERS")
				for _, a := range res.Apps {
					state := "awake"
					switch {
					case a.Sleeping:
						state = "asleep"
					case !a.Enabled && a.Eligible:
						state = "eligible"
					case !a.Enabled:
						state = "off"
					}
					blockers := "-"
					if len(a.BlockerCodes) > 0 {
						blockers = safeTerminalText(fmt.Sprint(a.BlockerCodes))
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", safeTerminalText(a.Name), state, a.IdleMinutes, blockers)
				}
				_ = tw.Flush()
			}, err
		},
	}
}

func appsGitSourcesCommand() apiCmd {
	return apiCmd{
		label: "apps git-sources",
		usage: func(prog string) string {
			return fmt.Sprintf("Usage: %s apps git-sources [flags]\n\nEvery app deployed from a git repository, with its repo and branch.\n", prog)
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			res, err := c.ListGitSourceSummaries(ctx)
			return res, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "APP\tREPO\tBRANCH")
				for _, g := range res {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", safeTerminalText(g.ServiceName), safeTerminalText(g.RepoURL), safeTerminalText(g.Branch))
				}
				_ = tw.Flush()
			}, err
		},
	}
}

func appsAccessSearchCommand() apiCmd {
	filters := map[string]*string{}
	return apiCmd{
		label: "apps access-search",
		args:  1,
		usage: func(prog string) string {
			return fmt.Sprintf(`Usage: %s apps access-search <app> [--host H] [--method M] [--path /prefix] [--q TEXT]
       [--status 404|5xx] [--since 1h] [--limit N] [--cursor C] [flags]

Searches the edge's recent request log for one app, newest first.
`, prog)
		},
		setup: func(fs *flag.FlagSet) {
			for _, name := range []string{"host", "method", "path", "q", "status", "since", "limit", "cursor"} {
				filters[name] = fs.String(name, "", "filter: "+name)
			}
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			q := url.Values{}
			for name, v := range filters {
				if *v != "" {
					q.Set(name, *v)
				}
			}
			res, err := c.SearchAppAccessLog(ctx, pos[0], q)
			return res, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "TIME\tSTATUS\tMETHOD\tHOST\tPATH\tMS")
				for _, r := range res.Records {
					_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%.0f\n", r.Time.UTC().Format(time.RFC3339), r.Status, safeTerminalText(r.Method), safeTerminalText(r.Host), safeTerminalText(r.Path), r.DurationMs)
				}
				_ = tw.Flush()
				if res.NextCursor != "" {
					_, _ = fmt.Fprintf(w, "# more rows: --cursor %s\n", safeTerminalText(res.NextCursor))
				}
			}, err
		},
	}
}

func rolloutAbortCommand() apiCmd {
	return apiCmd{
		label: "rollout abort",
		args:  1,
		usage: func(prog string) string {
			return fmt.Sprintf("Usage: %s rollout abort <app> [flags]\n\nRolls the app back to its previous succeeded deploy and releases a paused rollout.\n", prog)
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			res, err := c.AbortRollout(ctx, pos[0])
			return res, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "app %s: rollout aborted, rolling back to the previous deploy\n", safeTerminalText(pos[0]))
			}, err
		},
	}
}

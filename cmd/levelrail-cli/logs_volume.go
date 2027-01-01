package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func logsVolumeCommand() apiCmd {
	// ref: b2c44ce0a2b0
	var s apiclient.AllLogSearch
	var tr timeRangeFlags
	var apps, sources stringList
	return apiCmd{
		label: "logs volume",
		usage: logsUsage,
		args:  0,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&s.Text, "q", "", "full text phrase")
			fs.StringVar(&s.Level, "level", "", "minimum level: trace, debug, info, warn, error, fatal")
			fs.Var(&apps, "app", "limit to this app, repeatable (default every app you can read)")
			fs.Var(&sources, "source", "app, node or hub, repeatable (node and hub need root; default app)")
			fs.StringVar(&tr.since, "since", "", "how far back (default 1h)")
			fs.StringVar(&tr.from, "from", "", "RFC3339 window start")
			fs.StringVar(&tr.to, "to", "", "RFC3339 window end (default now)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			from, to, err := resolveTimeRange(tr, time.Now())
			if err != nil {
				return nil, nil, err
			}
			s.From, s.To, s.Apps, s.Sources = from, to, apps, sources
			res, err := c.GetLogVolume(ctx, s)
			return res, func(w io.Writer) { printLogVolume(w, res) }, err
		},
	}
}

// printLogVolume prints only buckets that hold lines.
func printLogVolume(w io.Writer, r apiclient.LogVolume) {
	if r.Total == 0 {
		_, _ = fmt.Fprintln(w, "no matching lines in this window")
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "START\tTOTAL\tFATAL\tERROR\tWARN")
	for _, b := range r.Buckets {
		if b.Total == 0 {
			continue
		}
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\n", b.Start.UTC().Format(time.RFC3339), b.Total, b.Levels["fatal"], b.Levels["error"], b.Levels["warn"])
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(w, "# %d lines in %s buckets across %d apps", r.Total, time.Duration(r.BucketSeconds)*time.Second, r.AppsSearched)
	if r.AppsSkipped > 0 {
		_, _ = fmt.Fprintf(w, ", %d skipped", r.AppsSkipped)
	}
	_, _ = fmt.Fprintln(w)
}

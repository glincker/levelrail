package main

import (
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runImagesIntegrity shows the last integrity result; --repair checks and repairs now.
func runImagesIntegrity(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4b3c38690331
	repair := false
	c, code, ok := parseImagesCall(prog, "images integrity", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&repair, "repair", false, "check now, restore lost rollback tags and recreate protection")
	})
	if !ok {
		return code
	}
	var (
		res apiclient.ImageIntegrity
		err error
	)
	if repair {
		res, err = c.client.CheckImageIntegrity(bg())
	} else {
		res, err = c.client.GetImageIntegrity(bg())
	}
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("images integrity: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, res, func() { printImageIntegrity(stdout, res, repair) })
}

func printImageIntegrity(w io.Writer, r apiclient.ImageIntegrity, repair bool) {
	_, _ = fmt.Fprintf(w, "rollback protection: %t  check interval: %s\n", r.HoldersEnabled, r.Interval)
	_, _ = fmt.Fprintf(w, "tracked images: %d  missing: %d\n", len(r.Images), r.Missing)
	if repair {
		_, _ = fmt.Fprintf(w, "tags restored: %d  holders created: %d  removed: %d  not readable: %d\n", r.Repaired, r.HoldersCreated, r.HoldersRemoved, r.Unchecked)
	}
	tw := tabwriter.NewWriter(w, 0, 8, 2, ' ', 0)
	for _, i := range r.Images {
		if i.Present {
			continue
		}
		since := ""
		if i.FirstMissingAt != nil {
			since = i.FirstMissingAt.Local().Format(time.DateTime)
		}
		_, _ = fmt.Fprintf(tw, "missing\t%s\t%s\t%s\t%s\n", i.App, i.DeployID, unpinnedImage(i.Image), since)
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(w, "host schedules: %s", r.HostScan.Status)
	if r.HostScan.Reason != "" {
		_, _ = fmt.Fprintf(w, " (%s)", r.HostScan.Reason)
	}
	_, _ = fmt.Fprintln(w)
	for _, f := range r.HostScan.Findings {
		_, _ = fmt.Fprintf(w, "  %s: %s\n", f.Path, f.Command)
	}
	for _, p := range r.HostScan.Unread {
		_, _ = fmt.Fprintf(w, "  not readable: %s\n", p)
	}
}

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runBackupsRetention implements "backups retention preview <app> <volume>".
func runBackupsRetention(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ca548d1fafc3
	usage := fmt.Sprintf("Usage:\n  %[1]s backups retention preview <app> <volume> [--retain-daily N --retain-weekly N --retain-monthly N]\n\nLists which backups the next prune would delete and which it keeps and why. Nothing is deleted.\nOmitted counts use the saved policy.\n", prog)
	if len(args) == 0 || args[0] != "preview" {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	c := newProtectionCmd(prog, "backups retention preview", usage, stdout, stderr, lookupEnv)
	var d, w, m int
	c.fs.IntVar(&d, "retain-daily", 0, "propose keeping the newest backup of each of the last N days")
	c.fs.IntVar(&w, "retain-weekly", 0, "propose keeping the newest backup of each of the last N weeks")
	c.fs.IntVar(&m, "retain-monthly", 0, "propose keeping the newest backup of each of the last N months")
	rest, exit, ok := c.parse(args[1:], 2)
	if !ok {
		return exit
	}
	var req apiclient.RetentionPreviewRequest
	c.fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "retain-daily":
			req.RetainDaily = &d
		case "retain-weekly":
			req.RetainWeekly = &w
		case "retain-monthly":
			req.RetainMonthly = &m
		}
	})
	out, err := c.client.PreviewVolumeRetention(context.Background(), rest[0], rest[1], req)
	if err != nil {
		return c.fail(fmt.Errorf("retention preview of %s/%s: %w", rest[0], rest[1], err))
	}
	return c.render(out, func() {
		if !out.Active {
			_, _ = fmt.Fprintln(stdout, "no retention policy is set: nothing would be deleted")
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "BACKUP\tAT\tSIZE\tACTION\tWHY KEPT")
		for _, it := range out.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\n", it.ID, it.At, humanBytes(it.SizeBytes), it.Action, it.Reasons)
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintf(stdout, "%d would be deleted, %d kept, %s freed\n", out.DeleteCount, out.KeepCount, humanBytes(out.FreedBytes))
	})
}

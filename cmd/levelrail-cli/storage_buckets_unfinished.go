package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func storageBucketUnfinishedUsage(prog string) string {
	// ref: a7de8ff61407
	return fmt.Sprintf(`Usage:
  %[1]s storage buckets unfinished [id]                    uploads that never finished, for one bucket or all
  %[1]s storage buckets unfinished remove <id> [--older-than 7d] [--dry-run] [--yes]

remove takes only uploads older than --older-than (default: the minimum age set on this server,
which is also the lowest value allowed). Age is measured from the last part received. An upload
that is still running is stopped and must start again.
%[2]s`, prog, commonFlagsHelp)
}

const (
	unfinishedNoneListed = "The provider listed none. Some S3 compatible servers, such as MinIO, only list them " +
		"for an exact file name, so this does not prove there are none."
	unfinishedCutOff = "the list is cut off, see the bucket_unfinished.list_max setting"
)

type bucketUnfinishedRow struct {
	BucketID string `json:"bucket_id"`
	Name     string `json:"name"`
	apiclient.BucketUnfinished
	Error string `json:"error,omitempty"`
}

func runBucketsUnfinished(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "remove" {
		return runBucketsUnfinishedRemove(prog, args[1:], stdout, stderr, lookupEnv)
	}
	c, code, ok := parseCLICall(prog, "storage buckets unfinished", storageBucketUnfinishedUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if c.fs.NArg() > 1 {
		return c.invalid("storage buckets unfinished takes at most one bucket id")
	}
	ctx := context.Background()
	var rows []bucketUnfinishedRow
	if c.fs.NArg() == 1 {
		res, err := c.client.ListBucketUnfinished(ctx, c.fs.Arg(0))
		if err != nil {
			return c.fail(fmt.Errorf("list unfinished uploads: %w", err))
		}
		rows = []bucketUnfinishedRow{{BucketID: c.fs.Arg(0), Name: c.fs.Arg(0), BucketUnfinished: res}}
	} else {
		buckets, err := c.client.ListStorageBuckets(ctx, "")
		if err != nil {
			return c.fail(fmt.Errorf("list buckets: %w", err))
		}
		for _, b := range buckets {
			row := bucketUnfinishedRow{BucketID: b.ID, Name: b.Name}
			res, err := c.client.ListBucketUnfinished(ctx, b.ID)
			if err != nil {
				row.Error = err.Error()
			}
			row.BucketUnfinished = res
			rows = append(rows, row)
		}
	}
	code = c.render(rows, func() {
		for _, row := range rows {
			printBucketUnfinished(stdout, row)
		}
	})
	for _, row := range rows {
		if row.Error != "" && code == exitOK {
			return exitCheckFailed
		}
	}
	return code
}

func printBucketUnfinished(w io.Writer, row bucketUnfinishedRow) {
	switch {
	case row.Error != "":
		_, _ = fmt.Fprintf(w, "%s: could not check: %s\n", row.Name, row.Error)
		return
	case !row.Supported:
		_, _ = fmt.Fprintf(w, "%s: not supported here\n", row.Name)
		return
	}
	if len(row.Uploads) == 0 {
		_, _ = fmt.Fprintf(w, "%s: %s\n", row.Name, unfinishedNoneListed)
		return
	}
	size := humanBytes(row.Bytes)
	for _, u := range row.Uploads {
		if !u.SizeKnown {
			size = "at least " + humanBytes(row.Bytes)
			break
		}
	}
	more := ""
	if row.Truncated {
		more = " (" + unfinishedCutOff + ")"
	}
	_, _ = fmt.Fprintf(w, "%s: %d unfinished uploads, %s%s\n", row.Name, len(row.Uploads), size, more)
	printUnfinishedUploads(w, row.Uploads)
}

func printUnfinishedUploads(w io.Writer, uploads []apiclient.BucketUnfinishedUpload) {
	if len(uploads) == 0 {
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STARTED\tSIZE\tKEY\tUPLOAD ID")
	for _, u := range uploads {
		size := "unknown"
		if u.SizeKnown {
			size = humanBytes(u.Bytes)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", u.Started.Local().Format(time.DateTime), size, u.Key, u.UploadID)
	}
	_ = tw.Flush()
}

func runBucketsUnfinishedRemove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var olderThan string
	var dryRun, yes bool
	c, code, ok := parseCLICall(prog, "storage buckets unfinished remove", storageBucketUnfinishedUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&olderThan, "older-than", "", "only uploads with no data for this many days, such as 7d")
		fs.BoolVar(&dryRun, "dry-run", false, "only show what would be removed")
		fs.BoolVar(&yes, "yes", false, "remove without asking")
	})
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, "storage buckets unfinished remove", "bucket id")
	if !ok {
		return exitUsage
	}
	days := 0
	if strings.TrimSpace(olderThan) != "" {
		n, err := parseOlderThanDays(olderThan)
		if err != nil || n < 1 {
			return c.invalid("--older-than must be at least one day, such as 7d")
		}
		days = n
	}
	ctx := context.Background()
	found, err := c.client.ListBucketUnfinished(ctx, id)
	if err != nil {
		return c.fail(fmt.Errorf("list unfinished uploads: %w", err))
	}
	if !found.Supported {
		return c.fail(fmt.Errorf("removing unfinished uploads is not supported here"))
	}
	seconds := int64(days) * int64(24*time.Hour/time.Second)
	if days > 0 && seconds < found.MinAgeSeconds {
		return c.invalid("--older-than is below the minimum age of %s set on this server", time.Duration(found.MinAgeSeconds)*time.Second)
	}
	var plan []apiclient.BucketUnfinishedUpload
	for _, u := range found.Uploads {
		if u.OldEnough && (days == 0 || time.Since(u.LastActivity) >= time.Duration(seconds)*time.Second) {
			plan = append(plan, u)
		}
	}
	if found.Truncated {
		_, _ = fmt.Fprintf(stderr, "Note: %s.\n", unfinishedCutOff)
	}
	if len(plan) == 0 || dryRun {
		return c.render(plan, func() {
			if len(found.Uploads) == 0 {
				_, _ = fmt.Fprintln(stdout, unfinishedNoneListed)
				return
			}
			_, _ = fmt.Fprintf(stdout, "%d of %d unfinished uploads are old enough to remove\n", len(plan), len(found.Uploads))
			printUnfinishedUploads(stdout, plan)
		})
	}
	if !yes {
		printUnfinishedUploads(stderr, plan)
	}
	if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("Remove these %d unfinished uploads (one that is still running is stopped and must start again)", len(plan)), yes, "--yes"); err != nil {
		return c.fail(err)
	}
	refs := make([]apiclient.BucketUnfinishedRef, 0, len(plan))
	for _, u := range plan {
		refs = append(refs, apiclient.BucketUnfinishedRef{Key: u.Key, UploadID: u.UploadID})
	}
	res, err := c.client.RemoveBucketUnfinished(ctx, id, seconds, refs)
	if err != nil {
		return c.fail(fmt.Errorf("remove unfinished uploads: %w", err))
	}
	code = c.render(res, func() {
		for _, r := range res.Results {
			_, _ = fmt.Fprintf(stdout, "%s: %s %s\n", r.Key, r.Result, r.Reason)
		}
		_, _ = fmt.Fprintf(stdout, "%d of %d uploads removed\n", res.Removed, len(refs))
	})
	if code == exitOK && res.Removed != len(refs) {
		return exitCheckFailed
	}
	return code
}

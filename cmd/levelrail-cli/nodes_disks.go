package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
)

// runNodesDisks implements "nodes disks".
func runNodesDisks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c9a2d1eaf6cd
	const label = "nodes disks"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	test := fs.String("test", "", "start a self-test: short or long (needs --disk)")
	disk := fs.String("disk", "", "disk name, such as sda")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes disks <node-id> [--disk sda --test short|long] [flags]\n\nShows stored disk health and which error counters grew.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		if fs.Parse(args) == nil {
			fs.Usage()
		}
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if (*test == "") != (*disk == "") {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if *test != "" {
		if err := client.StartDiskSelfTest(ctx, args[0], *disk, *test); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
	}
	res, err := client.GetNodeDiskHealth(ctx, args[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if len(res.Disks) == 0 {
			_, _ = fmt.Fprintln(stdout, "no disk readings recorded for this server")
			return
		}
		num := func(v *int64) string {
			if v == nil {
				return "-"
			}
			return strconv.FormatInt(*v, 10)
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "DISK\tREALLOCATED\tPENDING\tMEDIA ERRORS\tWEAR %\tGROWING\tSELF TEST")
		for _, d := range res.Disks {
			if len(d.Readings) == 0 {
				continue
			}
			r := d.Readings[len(d.Readings)-1]
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", d.Disk, num(r.Reallocated), num(r.Pending),
				num(r.MediaErrors), num(r.PercentUsed), strings.Join(d.Rising, ","), d.SelfTest)
		}
		_ = tw.Flush()
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

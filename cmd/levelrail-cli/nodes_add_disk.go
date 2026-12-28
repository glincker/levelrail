package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesAddDisk implements "nodes add-disk".
func runNodesAddDisk(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4db9537c09f5
	const label = "nodes add-disk"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	disk := fs.String("disk", "", "empty disk to add, such as sdb")
	confirm := fs.String("confirm", "", "type the disk name again to format it, everything on it is erased")
	otp := fs.String("otp", "", "authenticator code, needed with --confirm")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes add-disk <node-id> [--disk sdb [--confirm sdb --otp CODE]] [flags]\n\nWithout --disk lists disks. With --disk shows the plan. With --confirm formats\nand mounts it.\n\nFlags:\n", prog)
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
	if *confirm != "" && *confirm != *disk {
		_, _ = fmt.Fprintln(stderr, "--confirm must repeat the disk name exactly")
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	var res any
	var human func()
	if *disk == "" {
		list, err := client.ListNodeDisks(ctx, args[0])
		if err != nil {
			return fail(err)
		}
		res, human = list, func() {
			if !list.Supported {
				_, _ = fmt.Fprintln(stdout, list.Reason)
			}
			tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "DISK\tGIB\tEMPTY\tNOTE")
			for _, d := range list.Disks {
				_, _ = fmt.Fprintf(tw, "%s\t%d\t%t\t%s\n", d.Name, d.SizeBytes>>30, d.Empty, d.Reason)
			}
			_ = tw.Flush()
		}
	} else {
		plan, err := client.PlanNodeDisk(ctx, args[0], *disk)
		if err == nil && *confirm != "" {
			plan, err = client.FormatNodeDisk(apiclient.WithStepUpOTP(ctx, *otp), args[0], *disk, *confirm, plan.Fingerprint)
			err = stepUpHint(err)
		}
		if err != nil {
			return fail(err)
		}
		res, human = plan, func() { printDiskPlan(stdout, plan, *confirm != "") }
	}
	if err := renderResult(stdout, of.Format, of.Query, res, human); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printDiskPlan(w io.Writer, p apiclient.DiskPlan, done bool) {
	if done {
		_, _ = fmt.Fprintf(w, "%s is formatted and mounted at %s\n", p.Disk.Name, p.MountPath)
		return
	}
	_, _ = fmt.Fprintf(w, "Plan for %s (%d GiB), nothing has changed yet:\n", p.Disk.Name, p.Disk.SizeBytes>>30)
	for _, c := range p.Commands {
		_, _ = fmt.Fprintln(w, "  "+c)
	}
	_, _ = fmt.Fprintf(w, "Run again with --confirm %s to apply.\n", p.Disk.Name)
}

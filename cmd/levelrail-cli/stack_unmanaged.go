package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func stackUnmanaged(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: eadf81cadc37
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "stack unmanaged", "print the list as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s stack unmanaged [flags]\n\nLists apps and databases that no stack owns. Previews are left out.\n\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 0 {
		return usageError(stderr, prog, "stack unmanaged takes no arguments")
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ListUnmanaged(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list unmanaged resources: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printUnmanagedHuman(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printUnmanagedHuman(out io.Writer, res apiclient.UnmanagedResources) {
	if len(res.Apps)+len(res.Databases) == 0 {
		_, _ = fmt.Fprintln(out, "every app and database you can read is owned by a stack")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tNAME\tGROUP")
	for _, a := range res.Apps {
		group := a.App
		if group == "" {
			group = "-"
		}
		_, _ = fmt.Fprintf(tw, "app\t%s\t%s\n", a.Name, group)
	}
	for _, d := range res.Databases {
		_, _ = fmt.Fprintf(tw, "database\t%s\t-\n", d.Name)
	}
	_ = tw.Flush()
}

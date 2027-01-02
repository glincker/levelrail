package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// runAdoptInPlace implements "import adopt in-place": plan (default), apply, or export to move back.
func runAdoptInPlace(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 24e6c82b636d
	fs := flag.NewFlagSet(prog+" import adopt in-place", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, importAdoptUsage(prog)) }
	apiURL := fs.String("api-url", "", "control plane API base URL")
	profile := fs.String("profile", "", "named credentials profile for the control plane")
	jsonOut := fs.Bool("json", false, "print JSON")
	dry := fs.Bool("dry-run", true, "only print the plan; use --dry-run=false to adopt")
	moveBack := fs.String("move-back", "", "write the compose export of an adopted stack to --out")
	out := fs.String("out", ".", "folder for --move-back files")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	client := apiClientFromFlags(prog, *apiURL, "", *profile, lookupEnv)
	ctx := context.Background()
	if *moveBack != "" {
		exp, err := client.AdoptExport(ctx, *moveBack)
		if err != nil {
			return reportError(stdout, stderr, *jsonOut, fmt.Errorf("adopt export: %w", err))
		}
		if *jsonOut {
			return printJSONOrFail(stdout, stderr, exp)
		}
		if err := os.MkdirAll(*out, 0o750); err != nil {
			return reportError(stdout, stderr, *jsonOut, err)
		}
		for _, f := range exp.Files {
			p := filepath.Join(*out, filepath.Base(f.Name))
			if err := os.WriteFile(p, []byte(f.Content), 0o600); err != nil {
				return reportError(stdout, stderr, *jsonOut, err)
			}
			_, _ = fmt.Fprintf(stdout, "wrote %s\n", p)
		}
		return exitOK
	}
	res, err := client.AdoptInPlace(ctx, !*dry)
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("adopt in place: %w", err))
	}
	if *jsonOut {
		return printJSONOrFail(stdout, stderr, res)
	}
	for _, r := range res.Plan.Records {
		_, _ = fmt.Fprintf(stdout, "%-32s containers=%d\n", r.Name, len(r.Containers))
	}
	for _, s := range res.Plan.Skipped {
		_, _ = fmt.Fprintf(stdout, "skipped %s: %s\n", s.Subject, s.Message)
	}
	if res.Result == nil {
		_, _ = fmt.Fprintln(stdout, "Nothing was changed. Run again with --dry-run=false to adopt in place.")
		return exitOK
	}
	_, _ = fmt.Fprintf(stdout, "Adopted %d, restarts %d, ports identical %t, volumes identical %t\n",
		len(res.Result.Adopted), res.Result.Restarts, res.Result.PortsIdentical, res.Result.VolumesIdentical)
	return exitOK
}

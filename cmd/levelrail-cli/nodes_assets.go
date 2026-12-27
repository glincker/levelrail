package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func nodesAssetsUsage(prog string) string {
	// ref: b12457c74a11
	return fmt.Sprintf(`Usage:
  %[1]s nodes assets list [flags]           owner, serial and warranty of every server and device
  %[1]s nodes assets export [flags]         the same as CSV on stdout
  %[1]s nodes assets import <file> [flags]  save an edited export, all lines or none
`, prog)
}

func runNodesAssets(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, nodesAssetsUsage(prog))
		return exitUsage
	}
	sub := args[0]
	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, nodesAssetsUsage(prog))
		return exitOK
	case "list", "export", "import":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown nodes assets subcommand %q\n\n%s", prog, sub, nodesAssetsUsage(prog))
		return exitUsage
	}
	fs, tokenP, urlP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "nodes assets "+sub, "print JSON to stdout and nothing else", stderr)
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenP, urlP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	var csv []byte
	if sub == "import" {
		file, ok := requireOneArg(fs, stderr, prog, "nodes assets import", "CSV file")
		if !ok {
			return exitUsage
		}
		b, err := os.ReadFile(file) //nolint:gosec // the operator names the file to import
		if err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("read %s: %v", file, err))
		}
		csv = b
	}
	client := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	ctx := context.Background()

	switch sub {
	case "export":
		data, err := client.ExportAssetRecords(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("export asset records: %w", err))
		}
		if _, err := stdout.Write(data); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	case "import":
		n, err := client.ImportAssetRecords(ctx, csv)
		var rejected *apiclient.AssetImportError
		if errors.As(err, &rejected) {
			return reportError(stdout, stderr, jsonOut, newValidationError("%s", rejected.Error()))
		}
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("import asset records: %w", err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, map[string]int{"imported": n}, func() {
			_, _ = fmt.Fprintf(stdout, "imported %d asset records\n", n)
		})
	}
	items, err := client.ListAssetRecords(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list asset records: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, items, func() { printAssetRecords(stdout, items) })
}

func printAssetRecords(out io.Writer, items []apiclient.AssetRecord) {
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tNAME\tSERIAL\tOWNER\tRACK\tPURCHASED\tWARRANTY")
	for _, a := range items {
		warranty := dashIfEmpty(a.WarrantyUntil)
		if a.WarrantyStatus != "" {
			warranty += " (" + a.WarrantyStatus + ")"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", a.Kind, a.Name, dashIfEmpty(a.Serial), dashIfEmpty(a.Owner), dashIfEmpty(a.Rack), dashIfEmpty(a.PurchasedOn), warranty)
	}
	_ = tw.Flush()
}

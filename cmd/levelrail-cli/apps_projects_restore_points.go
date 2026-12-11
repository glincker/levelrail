package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsProjectsRestorePoints implements "apps projects restore-point create|list|show|restore|delete".
func runAppsProjectsRestorePoints(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b6ef11b68ea6
	if len(args) == 0 {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps projects restore-point <create|list|show|restore|delete> <project> [point] [flags]\n", prog)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "apps projects restore-point "+sub, "print as JSON", stderr)
	var label, target, confirm string
	var allowPartial bool
	switch sub {
	case "create":
		fs.StringVar(&label, "label", "", "label for the restore point")
		fs.StringVar(&target, "target", "", "backup target id (default: the first target)")
	case "restore":
		fs.StringVar(&confirm, "confirm", "", "the project name, required")
		fs.BoolVar(&allowPartial, "allow-partial", false, "restore what a partial point holds")
	case "list", "show", "delete":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown restore-point command %q\n", prog, sub)
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos := fs.Args()
	need := 2
	if sub == "create" || sub == "list" {
		need = 1
	}
	if len(pos) != need {
		_, _ = fmt.Fprintf(stderr, "%s: apps projects restore-point %s needs %d argument(s)\n", prog, sub, need)
		return exitUsage
	}
	if sub == "restore" && confirm == "" {
		_, _ = fmt.Fprintf(stderr, "%s: --confirm <project name> is required\n", prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	project := resolveProjectID(client, pos[0])
	var (
		out any
		err error
	)
	switch sub {
	case "create":
		out, err = client.CreateProjectRestorePoint(ctx, project, apiclient.CreateProjectRestorePointRequest{Label: label, TargetID: target})
	case "list":
		out, err = client.ListProjectRestorePoints(ctx, project)
	case "show":
		out, err = client.GetProjectRestorePoint(ctx, project, pos[1])
	case "restore":
		out, err = client.RestoreProjectRestorePoint(ctx, project, pos[1], apiclient.RestoreProjectRestorePointRequest{Confirm: confirm, AllowPartial: allowPartial})
	case "delete":
		if err = client.DeleteProjectRestorePoint(ctx, project, pos[1]); err == nil {
			_, _ = fmt.Fprintf(stdout, "deleted restore point %s\n", pos[1])
			return exitOK
		}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore point %s: %w", sub, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, out, func() { printRestorePoints(stdout, out) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printRestorePoints(w io.Writer, v any) {
	switch p := v.(type) {
	case []apiclient.ProjectRestorePoint:
		for _, x := range p {
			printRestorePoints(w, x)
		}
	case apiclient.ProjectRestorePoint:
		_, _ = fmt.Fprintf(w, "%s  %s  %s  %d item(s)  %s\n", p.ID, p.Status, p.CreatedAt, len(p.Items), p.Label)
	}
}

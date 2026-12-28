package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func releaseGroupsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s release-groups list
  %[1]s release-groups set <name> --apps api,worker,web [--health-timeout 300]
  %[1]s release-groups deploy <name> --images api=repo/api:v2,web=repo/web:v2 [--wait]
  %[1]s release-groups history <name>
  %[1]s release-groups rollback <name> --run ID
  %[1]s release-groups delete <name>

deploy --wait exits 5 when the run did not succeed.
`, prog)
}

// runReleaseGroups dispatches "release-groups <verb>".
func runReleaseGroups(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && strings.HasPrefix(args[0], "-") && args[0] != "-h" && args[0] != "--help" {
		fs, _, _, _, _, _, _ := apiFlagSet(prog, "release-groups", "print the result as JSON to stdout and nothing else", stderr)
		_ = fs.Parse(args)
		return exitUsage
	}
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, releaseGroupsUsage(prog))
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, releaseGroupsUsage(prog))
		return exitOK
	case "list", "set", "deploy", "history", "rollback", "delete":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown release-groups subcommand %q\n\n%s", prog, verb, releaseGroupsUsage(prog))
		return exitUsage
	}
	label := "release-groups " + verb
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var apps, images, runID string
	var healthTimeout int
	var wait bool
	switch verb {
	case "set":
		fs.StringVar(&apps, "apps", "", "comma-separated apps in deploy order")
		fs.IntVar(&healthTimeout, "health-timeout", 0, "seconds each app may take to become healthy (default 300)")
	case "deploy":
		fs.StringVar(&images, "images", "", "comma-separated app=image pairs")
		fs.BoolVar(&wait, "wait", false, "wait for the run to finish")
	case "rollback":
		fs.StringVar(&runID, "run", "", "run id from history")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, releaseGroupsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	wantArgs := 1
	if verb == "list" {
		wantArgs = 0
	}
	if fs.NArg() != wantArgs {
		fs.Usage()
		return exitUsage
	}
	name := fs.Arg(0)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var out any
	var err error
	switch verb {
	case "list":
		out, err = client.ListReleaseGroups(ctx)
	case "set":
		out, err = client.PutReleaseGroup(ctx, name, splitCSV(apps), healthTimeout)
	case "history":
		out, err = client.ListReleaseGroupRuns(ctx, name)
	case "delete":
		err = client.DeleteReleaseGroup(ctx, name)
		out = map[string]bool{"deleted": true}
	case "rollback":
		out, err = client.RollbackReleaseGroupRun(ctx, name, runID)
	case "deploy":
		pairs := map[string]string{}
		for _, p := range splitCSV(images) {
			app, image, found := strings.Cut(p, "=")
			if !found {
				return reportError(stdout, stderr, jsonOut, newValidationError("--images takes app=image pairs"))
			}
			pairs[app] = image
		}
		var run apiclient.ReleaseGroupRun
		run, err = client.StartReleaseGroupRun(ctx, name, pairs)
		if err == nil && wait {
			run, err = waitReleaseGroupRun(ctx, client, name, run.ID)
		}
		out = run
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	code := writeScheduledTaskResult(stdout, stderr, of, out, func() { printReleaseGroups(stdout, out) })
	if run, isRun := out.(apiclient.ReleaseGroupRun); code == exitOK && isRun && wait && run.Status != "succeeded" {
		return exitDeployFailed
	}
	return code
}

func waitReleaseGroupRun(ctx context.Context, client *apiclient.Client, name, id string) (apiclient.ReleaseGroupRun, error) {
	for {
		runs, err := client.ListReleaseGroupRuns(ctx, name)
		if err != nil {
			return apiclient.ReleaseGroupRun{}, err
		}
		for _, r := range runs {
			if r.ID == id && r.Status != "running" {
				return r, nil
			}
		}
		time.Sleep(2 * time.Second)
	}
}

func printReleaseGroups(out io.Writer, v any) {
	printRun := func(r apiclient.ReleaseGroupRun) {
		_, _ = fmt.Fprintf(out, "%s  %s  %s  by %s\n", r.ID, r.CreatedAt.Local().Format("2006-01-02 15:04"), r.Status, r.Actor)
		for _, s := range r.Steps {
			_, _ = fmt.Fprintf(out, "  %s  %s  %s %s\n", s.App, s.Status, s.Image, s.Error)
		}
	}
	switch v := v.(type) {
	case []apiclient.ReleaseGroup:
		if len(v) == 0 {
			_, _ = fmt.Fprintln(out, "no release groups")
		}
		for _, g := range v {
			status := "never run"
			if g.LastRun != nil {
				status = g.LastRun.Status
			}
			_, _ = fmt.Fprintf(out, "%s  %s  (%s)\n", g.Name, strings.Join(g.Apps, " -> "), status)
		}
	case apiclient.ReleaseGroup:
		_, _ = fmt.Fprintf(out, "%s  %s\n", v.Name, strings.Join(v.Apps, " -> "))
	case []apiclient.ReleaseGroupRun:
		for _, r := range v {
			printRun(r)
		}
	case apiclient.ReleaseGroupRun:
		printRun(v)
	default:
		_, _ = fmt.Fprintln(out, "deleted")
	}
}

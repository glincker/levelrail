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
	// ref: 624c7efa7b69
	return fmt.Sprintf(`Usage:
  %[1]s release-groups list
  %[1]s release-groups set <name> --apps api,worker,web [--health-timeout 300]
  %[1]s release-groups run <name> [--ref api=v1.4] [--image worker=repo/worker:14] [--wait [--timeout D]]
  %[1]s release-groups deploy <name> --images api=repo/api:v2,web=repo/web:v2 [--wait [--timeout D]]
  %[1]s release-groups cancel <name> --run ID
  %[1]s release-groups history <name>
  %[1]s release-groups rollback <name> --run ID
  %[1]s release-groups delete <name>

--ref builds that git ref; every build finishes before anything is rolled out. --ref and --image
repeat, and both take comma-separated pairs. --wait returns when the run ends or needs approval,
and exits 5 when it did not succeed.
--timeout stops waiting (default 1h); the run keeps going.
`, prog)
}

// releaseGroupWaitTimeout is how long --wait follows a release group run.
const releaseGroupWaitTimeout = time.Hour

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
	case "list", "set", "run", "deploy", "cancel", "history", "rollback", "delete":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown release-groups subcommand %q\n\n%s", prog, verb, releaseGroupsUsage(prog))
		return exitUsage
	}
	label := "release-groups " + verb
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var apps, images, runID string
	var healthTimeout int
	var refPairs, imagePairs repeatedPairs
	var wait bool
	var timeout time.Duration
	switch verb {
	case "set":
		fs.StringVar(&apps, "apps", "", "comma-separated apps in deploy order")
		fs.IntVar(&healthTimeout, "health-timeout", 0, "seconds each app may take to become healthy (default 300)")
	case "run", "deploy":
		fs.StringVar(&images, "images", "", "comma-separated app=image pairs")
		fs.Var(&imagePairs, "image", "app=image, repeatable")
		fs.Var(&refPairs, "ref", "app=git ref to build, repeatable")
		fs.BoolVar(&wait, "wait", false, "wait for the run to finish")
		fs.DurationVar(&timeout, "timeout", releaseGroupWaitTimeout, "with --wait, stop waiting after this long")
	case "rollback", "cancel":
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
	case "cancel":
		out, err = client.CancelReleaseGroupRun(ctx, name, runID)
	case "run", "deploy":
		imageMap, perr := pairMap("--image", append(splitCSV(images), imagePairs...))
		if perr != nil {
			return reportError(stdout, stderr, jsonOut, perr)
		}
		refMap, perr := pairMap("--ref", refPairs)
		if perr != nil {
			return reportError(stdout, stderr, jsonOut, perr)
		}
		var run apiclient.ReleaseGroupRun
		run, err = client.StartReleaseGroupRun(ctx, name, imageMap, refMap)
		if err == nil && wait {
			run, err = waitReleaseGroupRun(ctx, client, name, run.ID, timeout)
		}
		out = run
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	code := writeResult(stdout, stderr, of, out, func() { printReleaseGroups(stdout, out) })
	if run, isRun := out.(apiclient.ReleaseGroupRun); code == exitOK && isRun && wait && run.Status != "succeeded" && run.Status != "waiting_approval" {
		return exitDeployFailed
	}
	return code
}

// repeatedPairs collects a flag given several times, each holding comma-separated pairs.
type repeatedPairs []string

func (p *repeatedPairs) String() string { return strings.Join(*p, ",") }

func (p *repeatedPairs) Set(v string) error {
	*p = append(*p, splitCSV(v)...)
	return nil
}

func pairMap(flagName string, pairs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range pairs {
		app, value, found := strings.Cut(p, "=")
		if !found {
			return nil, newValidationError("%s takes app=value pairs", flagName)
		}
		out[app] = value
	}
	return out, nil
}

func waitReleaseGroupRun(ctx context.Context, client *apiclient.Client, name, id string, timeout time.Duration) (apiclient.ReleaseGroupRun, error) {
	deadline := time.Now().Add(timeout)
	for {
		r, err := client.GetReleaseGroupRun(ctx, name, id)
		if err != nil || (r.Status != "running" && r.Status != "building") {
			return r, err
		}
		if time.Now().After(deadline) {
			return r, fmt.Errorf("release group run %s is still running after %s; it keeps running, check it with: %s release-groups history %s", id, timeout, cliProg, shellWord(name))
		}
		time.Sleep(2 * time.Second)
	}
}

func printReleaseGroups(out io.Writer, v any) {
	printRun := func(r apiclient.ReleaseGroupRun) {
		_, _ = fmt.Fprintf(out, "%s  %s  %s  by %s\n", r.ID, r.CreatedAt.Local().Format("2006-01-02 15:04"), r.Status, r.Actor)
		for _, s := range r.Steps {
			what := s.Image
			if s.Ref != "" {
				what = s.Ref + " " + s.Commit + " " + s.Image
			}
			_, _ = fmt.Fprintf(out, "  %s  %s  %s %s\n", s.App, s.Status, what, s.Error)
			if s.Warnings != "" {
				_, _ = fmt.Fprintf(out, "    warning: %s\n", s.Warnings)
			}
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
		if v.Status == "waiting_approval" {
			_, _ = fmt.Fprintf(out, "waiting for approval: approve batch %s on the Approvals page\n", v.ID)
		}
	default:
		_, _ = fmt.Fprintln(out, "deleted")
	}
}

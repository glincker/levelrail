package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

type deployIDList []string

func (l *deployIDList) String() string     { return strings.Join(*l, ",") }
func (l *deployIDList) Set(v string) error { *l = append(*l, v); return nil }

func runAppsDeploysBisect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: a9bcd01e31f6
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps deploys bisect", "print the result as JSON to stdout and nothing else", stderr)
	var good, bad, skip deployIDList
	fs.Var(&good, "good", "deploy attempt ID that worked (repeatable, at least one)")
	fs.Var(&bad, "bad", "deploy attempt ID that was broken (repeatable, at least one)")
	fs.Var(&skip, "skip", "deploy attempt ID that cannot be tested (repeatable)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "usage: %s apps deploys bisect <name> --good ID --bad ID [--skip ID] [flags]\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fillName(fs, stderr, prog, "apps deploys bisect", "an app name", fs.Args())
	if len(rest) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: apps deploys bisect requires exactly one app name\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	if len(good) == 0 || len(bad) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--good and --bad are required"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.DeployBisect(context.Background(), rest[0], good, bad, skip)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("bisect deploys of app %q: %w", rest[0], err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printDeployBisectHuman(stdout, prog, rest[0], res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printDeployBisectHuman(w io.Writer, prog, app string, res apiclient.DeployBisectResource) {
	label := func(r apiclient.BisectRelease) string {
		return fmt.Sprintf("%s (image %s, %s)", r.DeployID, r.Image, r.StartedAt.Local().Format("2006-01-02 15:04"))
	}
	switch {
	case res.Culprit != nil:
		_, _ = fmt.Fprintf(w, "broke in: %s\n", label(*res.Culprit))
		_, _ = fmt.Fprintf(w, "compare:  %s apps deploys compare %s --from %s --to %s\n", prog, app, res.LastGood.DeployID, res.Culprit.DeployID)
	case res.Next != nil:
		_, _ = fmt.Fprintf(w, "try next: %s\n", label(*res.Next))
		_, _ = fmt.Fprintf(w, "%d releases left, about %d checks\n", res.Remaining, res.StepsLeft)
		_, _ = fmt.Fprintf(w, "roll back to it, check the app, then run again adding --good %[1]s or --bad %[1]s\n", res.Next.DeployID)
	default:
		_, _ = fmt.Fprint(w, "only skipped releases are left, one of these broke it:\n")
		for _, s := range res.Suspects {
			_, _ = fmt.Fprintf(w, "  %s\n", label(s))
		}
	}
}

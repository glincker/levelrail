package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsAliases implements "apps aliases <name> [--set a,b | --clear]".
func runAppsAliases(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1569f8395316
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps aliases", "print the aliases as JSON to stdout and nothing else", stderr)
	set := fs.String("set", "", "comma separated alias names that replace the current list")
	clearAll := fs.Bool("clear", false, "remove every alias")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps aliases <name> [--set a,b | --clear] [flags]\n\nExtra DNS names other apps on a shared private network reach this app by.\nWithout --set or --clear the current list is shown. A running app picks\nup a change on private networks live and on its own network at next restart.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps aliases", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if *set != "" && *clearAll {
		_, _ = fmt.Fprintln(stderr, "use either --set or --clear, not both")
		return exitUsage
	}
	var res apiclient.AppAliases
	var err error
	switch {
	case *set != "":
		res, err = client.SetAppAliases(context.Background(), name, splitAliasList(*set))
	case *clearAll:
		res, err = client.SetAppAliases(context.Background(), name, nil)
	default:
		res, err = client.GetAppAliases(context.Background(), name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("aliases for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if len(res.Aliases) == 0 {
			_, _ = fmt.Fprintf(stdout, "no aliases\nadd one: %s apps aliases %s --set NAME\n", prog, name)
			return
		}
		_, _ = fmt.Fprintln(stdout, strings.Join(res.Aliases, "\n"))
	})
}

func splitAliasList(csv string) []string {
	var out []string
	for _, p := range strings.Split(csv, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

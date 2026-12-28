package main

import (
	"context"
	"fmt"
	"io"
)

var developerStartTitles = map[string]string{
	"cli": "Sign this computer in", "apps": "Your apps", "preview": "Deploy your first preview", "agent": "Connect your coding agent",
}

// runStart implements "start": what a new teammate has left to set up.
func runStart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 315bd7e063a0
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "start", "print the progress as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s start [flags]\n\nShows your apps and what is left to set up: sign in, first preview, coding agent.\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetDeveloperStart(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read your setup progress: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		for _, s := range res.Steps {
			mark := "[ ]"
			if s.Done {
				mark = "[x]"
			}
			_, _ = fmt.Fprintf(stdout, "%s %s\n", mark, developerStartTitles[s.ID])
			if !s.Done && s.Command != "" {
				_, _ = fmt.Fprintf(stdout, "    %s\n", sanitizeServerText(s.Command))
			}
		}
		for _, a := range res.Apps {
			_, _ = fmt.Fprintf(stdout, "  %s  %s\n", sanitizeServerText(a.Name), sanitizeServerText(a.URL))
		}
		if res.AppsTotal > len(res.Apps) {
			_, _ = fmt.Fprintf(stdout, "  and %d more, see \"%s apps list\"\n", res.AppsTotal-len(res.Apps), prog)
		}
	})
}

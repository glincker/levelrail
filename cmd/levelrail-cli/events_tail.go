package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runEvents(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, eventsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "tail":
		return runEventsTail(prog, args[1:], stdout, stderr, lookupEnv)
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, eventsUsage(prog))
		return exitOK
	}
	_, _ = fmt.Fprint(stderr, eventsUsage(prog))
	return exitUsage
}

func runEventsTail(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "events tail", "print one JSON object per event", stderr)
	var app, typ string
	fs.StringVar(&app, "app", "", "only events of this app")
	fs.StringVar(&typ, "type", "", "only event types starting with this, such as apps.deploy")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, eventsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx, stop := interruptContext()
	defer stop()

	err := client.StreamChanges(ctx, func(msg apiclient.ChangeMessage) error {
		for _, ev := range msg.Events {
			if (app != "" && ev.ResourceID != app) || !strings.HasPrefix(ev.Type, typ) {
				continue
			}
			if jsonOut {
				if err := writeJSONLine(stdout, ev); err != nil {
					return err
				}
				continue
			}
			if _, err := fmt.Fprintf(stdout, "%s  %-20s %s %d\n", time.Now().Format(time.RFC3339), ev.Type, ev.ResourceID, ev.Status); err != nil {
				return fmt.Errorf("write event: %w", err)
			}
		}
		return nil
	})
	if ctx.Err() != nil {
		return exitOK
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("tail events: %w", err))
	}
	return exitOK
}

func eventsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s events tail [--app NAME] [--type PREFIX] [--json]

Streams deploy and alert events of the apps your token can read until interrupted.
`, prog)
}

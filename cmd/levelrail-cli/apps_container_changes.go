package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Lists files each running container changed since it was created from its image.
func runAppsContainerChanges(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 110e0d4758ee
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps container-changes", "print the changes as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s apps container-changes <name> [flags]\n\nShows which files changed inside an app's running containers since they were\ncreated from their image, and flags suspicious ones: executables, system\nbinaries and libraries, credential files and scheduled jobs. Only paths are\nreported, never file contents. For a clean container run \"%[1]s apps restart\n<name>\". Apps on remote nodes are not supported yet.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps container-changes", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	changes, err := client.GetAppContainerChanges(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get container changes for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, changes, func() { printContainerChangesHuman(stdout, prog, changes) })
}

func printContainerChangesHuman(out io.Writer, prog string, res apiclient.AppContainerChanges) {
	for _, c := range res.Containers {
		_, _ = fmt.Fprintf(out, "container %s (%s): %d changed, %d suspicious\n", c.ID, c.Name, c.Total, c.Suspicious)
		for _, e := range c.Entries {
			mark := " "
			if e.Suspicious {
				mark = "!"
			}
			_, _ = fmt.Fprintf(out, "  %s %-8s  %s", mark, e.Kind, printablePath(e.Path))
			if len(e.Reasons) > 0 {
				_, _ = fmt.Fprintf(out, "  [%s]", strings.Join(e.Reasons, ","))
			}
			_, _ = fmt.Fprintln(out)
		}
		if c.Noise > 0 {
			_, _ = fmt.Fprintf(out, "  %d in temporary, log, cache or volume paths, not listed\n", c.Noise)
		}
		if c.Omitted > 0 {
			_, _ = fmt.Fprintf(out, "  %d more not listed\n", c.Omitted)
		}
		if c.Truncated {
			_, _ = fmt.Fprintln(out, "  the diff is larger than the examined limit")
		}
	}
	if res.Unchecked > 0 {
		_, _ = fmt.Fprintf(out, "\nWARNING: incomplete check, %d changed path(s) were not examined. Treat this result as unknown for them.\n", res.Unchecked)
	}
	if res.Suspicious > 0 {
		_, _ = fmt.Fprintf(out, "\n%d suspicious change(s). If you did not expect them, investigate first, then replace the containers with a clean copy: %s apps restart %s\n", res.Suspicious, prog, res.App)
		return
	}
	_, _ = fmt.Fprintf(out, "\nNothing flagged. This is a hint, not proof the containers are clean. To replace them with a clean copy: %s apps restart %s\n", prog, res.App)
}

// printablePath quotes names a process inside the container could use to rewrite the terminal.
func printablePath(p string) string {
	if strings.IndexFunc(p, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return strconv.Quote(p)
	}
	return p
}

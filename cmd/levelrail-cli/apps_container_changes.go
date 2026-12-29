package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Lists files each running container changed since it was created from its image.
func runAppsContainerChanges(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 110e0d4758ee
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps container-changes", "print the changes as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %[1]s apps container-changes <name> [flags]\n\nShows which files changed inside an app's running containers since they were\ncreated from their image, and flags suspicious ones: executables, system\nbinaries and libraries, credential files and scheduled jobs. Only paths are\nreported, never file contents. For a clean container run \"%[1]s apps restart\n<name>\". Apps on remote nodes are not supported yet.\n\nWith --apply the suggested tmpfs mounts and a read-only root are set after a\nconfirmation (the container is recreated). --undo takes the token it prints.\n\nFlags:\n", prog))
	apply := fs.Bool("apply", false, "set the suggested read-only root and tmpfs mounts")
	undo := fs.String("undo", "", "undo a lock-down with the token --apply printed")
	yes := fs.Bool("yes", false, "with --apply or --undo, do not ask")

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps container-changes", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	if *undo != "" {
		return runLockdownUndo(client, prog, name, *undo, *yes, jsonOut, of, stdout, stderr)
	}
	changes, err := client.GetAppContainerChanges(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get container changes for app %q: %w", name, err))
	}
	if *apply {
		return runLockdownApply(client, prog, name, changes.Lockdown, *yes, jsonOut, of, stdout, stderr)
	}
	return writeResult(stdout, stderr, of, changes, func() { printContainerChangesHuman(stdout, prog, changes) })
}

func runLockdownApply(client *Client, prog, name string, s apiclient.LockdownSuggestion, yes, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	if !s.Available || s.Truncated || len(s.Blocked) > 0 {
		printLockdown(stderr, s)
		return reportError(stdout, stderr, jsonOut, newValidationError("the lock-down suggestion for %q cannot be applied", name))
	}
	printLockdown(stderr, s)
	if len(s.Volumes) > 0 {
		_, _ = fmt.Fprintln(stderr, "The volume paths are NOT mounted: writes to them will fail.")
	}
	if err := confirmAction(stdinSource, stderr, "Set a read-only root on "+name+" and recreate it", yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	res, err := client.ApplyAppLockdown(context.Background(), name, apiclient.LockdownRequest{Tmpfs: s.Tmpfs, Volumes: s.Volumes})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("apply lock-down to app %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s now has a read-only root.\n", name)
		if res.Previous == nil {
			return
		}
		if raw, err := json.Marshal(res.Previous); err == nil {
			_, _ = fmt.Fprintf(stdout, "Undo: %s apps container-changes %s --undo %s\n", prog, name, base64.RawURLEncoding.EncodeToString(raw))
		}
	})
}

func runLockdownUndo(client *Client, prog, name, token string, yes, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	var state apiclient.LockdownState
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err == nil {
		err = json.Unmarshal(raw, &state)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("--undo needs the token that %s apps container-changes --apply printed", prog))
	}
	if err := confirmAction(stdinSource, stderr, "Undo the lock-down on "+name+" and recreate it", yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	res, err := client.ApplyAppLockdown(context.Background(), name, apiclient.LockdownRequest{Undo: &state})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("undo lock-down of app %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, res, func() { _, _ = fmt.Fprintf(stdout, "%s: lock-down undone.\n", name) })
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
	printLockdown(out, res.Lockdown)
	if res.Unchecked > 0 {
		_, _ = fmt.Fprintf(out, "\nWARNING: incomplete check, %d changed path(s) were not examined. Treat this result as unknown for them.\n", res.Unchecked)
	}
	if res.Suspicious > 0 {
		_, _ = fmt.Fprintf(out, "\n%d suspicious change(s). If you did not expect them, investigate first, then replace the containers with a clean copy: %s apps restart %s\n", res.Suspicious, prog, res.App)
		return
	}
	_, _ = fmt.Fprintf(out, "\nNothing flagged. This is a hint, not proof the containers are clean. To replace them with a clean copy: %s apps restart %s\n", prog, res.App)
}

func printLockdown(out io.Writer, s apiclient.LockdownSuggestion) {
	switch {
	case s.Reason == "too_young":
		_, _ = fmt.Fprintf(out, "\nNo lock-down suggestion yet: the newest container has run %s, under the %s needed.\n",
			time.Duration(s.AgeSeconds)*time.Second, time.Duration(s.MinAgeSeconds)*time.Second)
		return
	case s.Reason != "":
		_, _ = fmt.Fprintln(out, "\nNo lock-down suggestion: the container's age is unknown.")
		return
	case !s.Available:
		return
	}
	_, _ = fmt.Fprintln(out, "\nLock-down suggestion for a read-only root:")
	for _, group := range []struct {
		label string
		paths []string
	}{{"tmpfs", s.Tmpfs}, {"volume", s.Volumes}, {"blocks a read-only root", s.Blocked}} {
		for _, p := range group.paths {
			_, _ = fmt.Fprintf(out, "  %s: %s\n", group.label, printablePath(p))
		}
	}
	if len(s.Tmpfs)+len(s.Volumes)+len(s.Blocked) == 0 {
		_, _ = fmt.Fprintln(out, "  no writes seen outside mounted paths")
	}
	if s.Truncated {
		_, _ = fmt.Fprintln(out, "  more paths not listed")
	}
}

// printablePath quotes names a process inside the container could use to rewrite the terminal.
func printablePath(p string) string {
	if strings.IndexFunc(p, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return strconv.Quote(p)
	}
	return p
}

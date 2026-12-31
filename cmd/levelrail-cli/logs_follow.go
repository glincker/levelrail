package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	// envLogFollowMaxApps caps how many apps one command streams at once.
	envLogFollowMaxApps     = "APP_LOG_FOLLOW_MAX_APPS"
	defaultLogFollowMaxApps = 10
)

// appLogEntry is one JSON Lines record of a merged stream.
type appLogEntry struct {
	App string `json:"app"`
	logStreamEntry
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	// ref: 8afccbcba030
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func runLogsFollow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "logs follow", "print one JSON object per line", stderr)
	var project string
	var tags stringListFlag
	var tail int
	var timestamps bool
	var filterFlags logFilterFlags
	filterFlags.register(fs)
	fs.StringVar(&project, "project", "", "follow every app of this project (name or id)")
	fs.Var(&tags, "tag", "follow every app with this tag (repeatable)")
	fs.IntVar(&tail, "tail", 0, "how much recent output to start from, per app")
	fs.BoolVar(&timestamps, "timestamps", false, "prefix each line with its time")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %[1]s logs follow <app>... [flags]\n  %[1]s logs follow --project NAME [flags]\n\nStreams several apps as one output, each line starting with the app name,\nuntil Ctrl+C. %[2]s caps the app count (default %[3]d).\n\nFlags:\n", prog, envLogFollowMaxApps, defaultLogFollowMaxApps))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	filter, err := filterFlags.build()
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if tail < 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--tail must not be negative"))
	}
	names := fs.Args()
	selecting := project != "" || len(tags) > 0
	if (len(names) > 0) == selecting {
		return reportError(stdout, stderr, jsonOut, newValidationError("pass app names, or --project and --tag, not both and not neither"))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if selecting {
		q := apiclient.AppListQuery{Tags: tags}
		if project != "" {
			q.Project = resolveProjectID(client, project)
		}
		apps, lerr := client.ListAppsFiltered(ctx, q)
		if lerr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list apps: %w", lerr))
		}
		for _, a := range apps {
			names = append(names, a.Name)
		}
		if len(names) == 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("no app matches --project or --tag"))
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if limit := envInt(lookupEnv, envLogFollowMaxApps, defaultLogFollowMaxApps); len(names) > limit {
		return reportError(stdout, stderr, jsonOut, newValidationError("%d apps selected, the limit is %d (%s)", len(names), limit, envLogFollowMaxApps))
	}

	width := 0
	for _, n := range names {
		width = max(width, len(n))
	}
	var mu sync.Mutex
	errOut := lockedWriter{mu: &mu, w: stderr}
	window := logFollowWindow(lookupEnv)
	var wg sync.WaitGroup
	failures := make([]error, len(names))
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			emit := func(e logStreamEntry) error {
				if !filter.match(e.Stream, safeLogText(e.Line)) {
					return nil
				}
				mu.Lock()
				defer mu.Unlock()
				if of.Format == outputJSON || of.Format == outputNDJSON {
					return writeJSONLine(stdout, appLogEntry{App: name, logStreamEntry: e})
				}
				prefix := fmt.Sprintf("%-*s | ", width, name)
				if timestamps {
					if at, perr := time.Parse(time.RFC3339Nano, e.At); perr == nil {
						prefix += at.Format(time.RFC3339) + " "
					}
				}
				_, werr := fmt.Fprintf(stdout, "%s%s %s\n", prefix, e.Stream, safeLogText(e.Line))
				return werr
			}
			n := tail
			ferr := followLogStream(ctx, errOut, window, func(ctx context.Context, on func(logStreamEntry) error) error {
				first := n
				n = 0
				return client.StreamLogsTail(ctx, name, first, on)
			}, emit)
			if ferr != nil && !errors.Is(ferr, context.Canceled) {
				failures[i] = ferr
				_, _ = fmt.Fprintf(errOut, "%s: log stream ended: %v\n", name, ferr)
			}
		}()
	}
	wg.Wait()

	failed := slices.DeleteFunc(failures, func(e error) bool { return e == nil })
	if len(failed) == len(names) {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("stream logs for %s: %w", strings.Join(names, ", "), errors.Join(failed...)))
	}
	return exitOK
}

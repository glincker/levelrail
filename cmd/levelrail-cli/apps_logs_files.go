package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const logFileFollowMaxWait = time.Minute

// logFileFollowInterval is a variable so tests do not wait.
var logFileFollowInterval = 4 * time.Second

type cliLogFile struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

type cliLogFiles struct {
	Files      []cliLogFile `json:"files"`
	Truncated  bool         `json:"truncated,omitempty"`
	Searchable bool         `json:"searchable"`
}

type cliLogTail struct {
	Path      string   `json:"path"`
	Size      int64    `json:"size"`
	Lines     []string `json:"lines"`
	Truncated bool     `json:"truncated,omitempty"`
}

// newLogLines returns the lines of next that follow what prev already showed.
func newLogLines(prev, next []string) []string {
	// ref: 9463d7df6c43
	for n := min(len(prev), len(next)); n > 0; n-- {
		tail := prev[len(prev)-n:]
		same := true
		for i := range tail {
			if tail[i] != next[i] {
				same = false
				break
			}
		}
		if same {
			return next[n:]
		}
	}
	return next
}

// runAppsLogFiles implements "apps log-files <name> [--path <file>] [--follow]".
func runAppsLogFiles(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "apps log-files"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the API result as JSON to stdout and nothing else", stderr)
	var file string
	var lines int
	var follow bool
	fs.StringVar(&file, "path", "", "show the end of this file inside the container; without it, list the log files found")
	fs.IntVar(&lines, "lines", 0, "how many lines from the end to show (server default 200)")
	fs.BoolVar(&follow, "follow", false, "keep printing new lines until Ctrl+C (needs --path)")
	fs.BoolVar(&follow, "f", false, "shorthand for --follow")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s apps log-files <name>                              list log files in the running container\n  %[1]s apps log-files <name> --path <file> [--follow]     show the last lines of one file\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	if follow && file == "" {
		_, _ = fmt.Fprintf(stderr, "%s: %s --follow needs --path\n", prog, label)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	get := func(target string, into any) error {
		raw, err := client.Raw(ctx, http.MethodGet, target, nil)
		if err != nil {
			return fmt.Errorf("%s %s: %w", label, name, err)
		}
		return json.Unmarshal(raw, into)
	}
	base := "/api/v1/apps/" + url.PathEscape(name) + "/log-files"

	if file == "" {
		var res cliLogFiles
		if err := get(base, &res); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			switch {
			case !res.Searchable:
				_, _ = fmt.Fprintf(stdout, "%s's image has no find command, pass the file with --path\n", name)
			case len(res.Files) == 0:
				_, _ = fmt.Fprintf(stdout, "no log files found in %s, pass the file with --path\n", name)
			}
			for _, f := range res.Files {
				_, _ = fmt.Fprintf(stdout, "%s  %d  %s\n", f.Modified, f.Size, f.Path)
			}
		})
	}

	query := url.Values{"path": {file}}
	if lines != 0 {
		query.Set("lines", strconv.Itoa(lines))
	}
	target := base + "/tail?" + query.Encode()
	var res cliLogTail
	if err := get(target, &res); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if !follow {
		return writeScheduledTaskResult(stdout, stderr, of, res, func() { printLogLines(stdout, res.Lines) })
	}
	printLogLines(stdout, res.Lines)
	wait := logFileFollowInterval
	for {
		select {
		case <-ctx.Done():
			return exitOK
		case <-time.After(wait):
		}
		var next cliLogTail
		if err := get(target, &next); err != nil {
			if ctx.Err() != nil {
				return exitOK
			}
			if after, limited := logFileBackoff(wait, err); limited {
				wait = after
				continue
			}
			return reportError(stdout, stderr, jsonOut, err)
		}
		wait = logFileFollowInterval
		printLogLines(stdout, newLogLines(res.Lines, next.Lines))
		res = next
	}
}

// logFileBackoff returns the next wait after a rate limited poll: at least Retry-After, else double.
func logFileBackoff(wait time.Duration, err error) (time.Duration, bool) {
	var apiErr *apiclient.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTooManyRequests {
		return 0, false
	}
	return max(apiErr.RetryAfter, min(2*wait, logFileFollowMaxWait)), true
}

func printLogLines(w io.Writer, lines []string) {
	for _, l := range lines {
		_, _ = fmt.Fprintln(w, l)
	}
}

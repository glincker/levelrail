package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const appQueuesWatchEvery = 5 * time.Second

func runAppsQueues(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: adff4af308e7
	if len(args) > 0 && args[0] == "retry" {
		return runAppsQueuesRetry(prog, args[1:], stdout, stderr, lookupEnv)
	}
	args, failed := takeBoolFlag(args, "--failed")
	args, watch := takeBoolFlag(args, "--watch")
	var database, prefix string
	cmd := apiCmd{
		label: "apps queues", usage: appsQueuesUsage, args: 1, optional: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&database, "database", "", "linked database to read (needed with a queue name when the app links several)")
			fs.StringVar(&prefix, "prefix", "", "queue key prefix (default bull)")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			data, err := c.AppQueues(ctx, pos[0], database, "")
			if err != nil {
				return nil, nil, err
			}
			queue := ""
			if len(pos) > 1 {
				queue = pos[1]
			}
			if failed && queue == "" {
				return nil, nil, newValidationError("--failed needs a queue name")
			}
			if queue != "" && !hasQueue(data, queue, prefix) {
				return nil, nil, missingQueueError(data, queue)
			}
			if !failed {
				return data, func(w io.Writer) { printAppQueues(w, data, queue) }, nil
			}
			name, keyPrefix, err := queueDatabase(data, queue, prefix)
			if err != nil {
				return nil, nil, err
			}
			jobs, err := c.AppQueueFailures(ctx, pos[0], name, queue, keyPrefix)
			if err != nil {
				return nil, nil, err
			}
			return jobs, func(w io.Writer) { printQueueFailures(w, jobs) }, nil
		},
	}
	code := runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
	if !watch || code != exitOK {
		return code
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return exitOK
		case <-time.After(appQueuesWatchEvery):
		}
		_, _ = fmt.Fprintln(stdout)
		if code = runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv); code != exitOK {
			return code
		}
	}
}

func hasQueue(data apiclient.AppQueues, queue, prefix string) bool {
	return slices.ContainsFunc(data.Databases, func(d apiclient.AppQueuesDatabase) bool {
		return slices.ContainsFunc(d.Queues, func(q apiclient.AppQueue) bool { return q.Name == queue && (prefix == "" || q.Prefix == prefix) })
	})
}

// missingQueueError is "not found" only when every linked database was read completely.
func missingQueueError(data apiclient.AppQueues, queue string) error {
	var unread []string
	for _, d := range data.Databases {
		if d.State != "ok" {
			unread = append(unread, sanitizeServerText(d.Name)+": "+codeText(queuesStateText, d.State))
		}
	}
	if len(unread) == 0 {
		return &apiError{StatusCode: http.StatusNotFound, Code: "not_found", Message: fmt.Sprintf("no queue named %q was found", queue)}
	}
	return &apiError{StatusCode: http.StatusConflict, Code: "queue_unknown",
		Message: fmt.Sprintf("queue %q was not seen, but it cannot be ruled out (%s)", queue, strings.Join(unread, "; "))}
}

// queueDatabase finds which linked database holds queue, so --database is only needed when it is ambiguous.
func queueDatabase(data apiclient.AppQueues, queue, prefix string) (string, string, error) {
	var names, prefixes []string
	for _, d := range data.Databases {
		for _, q := range d.Queues {
			if q.Name == queue && (prefix == "" || q.Prefix == prefix) {
				names, prefixes = append(names, d.Name), append(prefixes, q.Prefix)
			}
		}
	}
	switch len(names) {
	case 0:
		return "", "", newValidationError("no queue %q was found, list them without a queue name", queue)
	case 1:
		return names[0], prefixes[0], nil
	}
	return "", "", newValidationError("queue %q exists more than once, pass --database (%s) and --prefix", queue, strings.Join(names, ", "))
}

var (
	queuesStateText = map[string]string{
		"partial":     "partial: the key scan was cut off, more queues may exist",
		"suspended":   "the database is suspended",
		"unreachable": "the database could not be reached",
		"unreadable":  "the database answered, but its queues could not be read",
		"no_access":   "you do not have read access to this database",
		"external":    "external database, its queues are not read",
	}
	queueStatusText = map[string]string{
		"paused":         "paused",
		"no_worker":      "no worker is active",
		"not_processing": "no job is being worked on",
		"has_failures":   "has failed jobs",
	}
)

func codeText(m map[string]string, code string) string {
	if s, ok := m[code]; ok {
		return s
	}
	return sanitizeServerText(code)
}

func queueNumber(n *int64) string {
	if n == nil {
		return "?"
	}
	return strconv.FormatInt(*n, 10)
}

func queueSentence(q apiclient.AppQueue) string {
	if q.Status == "" {
		return ""
	}
	parts := []string{queueNumber(q.Waiting) + " waiting"}
	if q.OldestWaitingSeconds != nil {
		parts = append(parts, "oldest "+(time.Duration(*q.OldestWaitingSeconds)*time.Second).String())
	}
	return sanitizeServerText(q.Name) + ": " + strings.Join(append(parts, codeText(queueStatusText, q.Status)), ", ")
}

func printAppQueues(w io.Writer, data apiclient.AppQueues, only string) {
	if len(data.Databases) == 0 {
		_, _ = fmt.Fprintln(w, "this app links no Redis compatible database")
		return
	}
	for _, d := range data.Databases {
		label := sanitizeServerText(d.Name)
		if d.State != "ok" {
			_, _ = fmt.Fprintf(w, "%s: %s\n", label, codeText(queuesStateText, d.State))
		}
		if d.State != "ok" && d.State != "partial" {
			continue
		}
		if len(d.Queues) == 0 {
			_, _ = fmt.Fprintf(w, "%s: no queues found\n", label)
			continue
		}
		tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "DATABASE\tQUEUE\tWAITING\tACTIVE\tDELAYED\tFAILED\tWORKERS")
		var notes []string
		if only != "" && !slices.ContainsFunc(d.Queues, func(q apiclient.AppQueue) bool { return q.Name == only }) {
			continue
		}
		for _, q := range d.Queues {
			if only != "" && q.Name != only {
				continue
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", label, sanitizeServerText(q.Name),
				queueNumber(q.Waiting), queueNumber(q.Active), queueNumber(q.Delayed), queueNumber(q.Failed), queueNumber(q.Workers))
			if s := queueSentence(q); s != "" {
				notes = append(notes, s)
			}
		}
		_ = tw.Flush()
		for _, n := range notes {
			_, _ = fmt.Fprintln(w, n)
		}
	}
}

func printQueueFailures(w io.Writer, data apiclient.AppQueueFailures) {
	switch {
	case data.DetailsHidden:
		_, _ = fmt.Fprintln(w, "failure details are hidden, they need read:sensitive and read access to the database")
		return
	case data.State != "ok":
		_, _ = fmt.Fprintln(w, codeText(queuesStateText, data.State))
		return
	case len(data.Jobs) == 0:
		_, _ = fmt.Fprintln(w, "no failed jobs")
		return
	}
	for _, j := range data.Jobs {
		_, _ = fmt.Fprintf(w, "%s  %s  attempts %s  %s\n  %s\n", sanitizeServerText(j.ID), orDash(sanitizeServerText(j.Name)),
			queueNumber(j.Attempts), orDash(sanitizeServerText(j.FailedAt)), orDash(sanitizeServerText(j.Reason)))
	}
}

func appsQueuesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps queues <name> [QUEUE] [flags]
  %[1]s apps queues retry <name> <QUEUE> (--job ID | --all) [--preview] [--yes]

Shows the job queues (BullMQ layout) in the Redis compatible databases an app
links: waiting, active, delayed, failed and workers. "?" means unknown.
Reading never writes to the database. "retry" runs the app's own bullmq in a
one-off job to retry failed jobs; it needs the access of a one-off command.

Flags:
  --failed              with QUEUE: list the newest failed jobs (needs read access to the database)
  --watch               read again every few seconds until interrupted
  --database string     linked database to read
  --prefix string       queue key prefix (default bull)
  --token string        API token (default: %[2]s env var, then the credentials file)
  --api-url string      control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string      named credentials profile to read
  --json                print the result as JSON to stdout, nothing else
  -h, --help            show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

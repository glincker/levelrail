package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	queueRetryMarker  = "LR_QUEUE_RETRY "
	queueRetryUnknown = "unknown"
	queueRetryPoll    = 2 * time.Second
)

var queueRetryResults = map[string]string{
	"nothing_failed":  "there is no failed job to retry",
	"library_missing": "the app's image cannot load bullmq, nothing was changed",
	"job_not_found":   "no job with that id, nothing was changed",
	"job_not_failed":  "that job is not in the failed state, nothing was changed",
	"connect_failed":  "the job could not connect to the database, nothing was changed",
	"failed":          "the job stopped with an error, check the queue before trying again",
	queueRetryUnknown: "the job reported no result (node missing, an app on another server, or the run failed)",
}

type queueRetryOutcome struct {
	RunID     string `json:"run_id"`
	Result    string `json:"result"`
	Retried   int    `json:"retried"`
	Errors    int    `json:"errors"`
	Remaining *int   `json:"remaining"`
}

// parseQueueRetry reads the last result line the retry script printed.
func parseQueueRetry(runID, output string) queueRetryOutcome {
	// ref: caf18065c9b4
	out := queueRetryOutcome{RunID: runID, Result: queueRetryUnknown}
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		rest, ok := strings.CutPrefix(strings.TrimSpace(lines[i]), queueRetryMarker)
		if !ok {
			continue
		}
		var parsed queueRetryOutcome
		if json.Unmarshal([]byte(rest), &parsed) == nil && parsed.Result != "" {
			parsed.RunID = runID
			return parsed
		}
	}
	return out
}

func (o queueRetryOutcome) ok() bool {
	return (o.Result == "done" && o.Errors == 0) || o.Result == "nothing_failed"
}

func waitQueueRetry(ctx context.Context, c *Client, runID string, timeout time.Duration) (queueRetryOutcome, error) {
	deadline := time.Now().Add(timeout)
	for {
		job, err := c.GetOneShotJob(ctx, runID)
		if err != nil {
			return queueRetryOutcome{}, fmt.Errorf("retry run %s was started, but following it failed: %w", runID, err)
		}
		if job.State != "Running" {
			return parseQueueRetry(runID, job.Output), nil
		}
		if !time.Now().Before(deadline) {
			return queueRetryOutcome{}, fmt.Errorf("retry run %s is still running after %s", runID, timeout)
		}
		time.Sleep(queueRetryPoll)
	}
}

func printQueueRetry(w io.Writer, o queueRetryOutcome) {
	if o.Result == "done" {
		_, _ = fmt.Fprintf(w, "retried %d job(s), %d could not be retried\n", o.Retried, o.Errors)
		if o.Remaining != nil {
			_, _ = fmt.Fprintf(w, "failed jobs still in the queue: %d\n", *o.Remaining)
		}
		return
	}
	text, known := queueRetryResults[o.Result]
	if !known {
		text = sanitizeServerText(o.Result)
	}
	_, _ = fmt.Fprintln(w, text)
	_, _ = fmt.Fprintf(w, "run: GET /api/v1/jobs/runs/%s\n", sanitizeServerText(o.RunID))
}

func printQueueRetryCommand(w io.Writer, plan apiclient.AppQueueRetry) {
	words := make([]string, 0, len(plan.Command))
	for i, a := range plan.Command {
		if i == 2 {
			a = "<retry script>"
		}
		words = append(words, shellWord(sanitizeServerText(a)))
	}
	_, _ = fmt.Fprintf(w, "would run in the app's image: %s\n", strings.Join(words, " "))
	_, _ = fmt.Fprintf(w, "connects with: %s\n", sanitizeServerText(strings.Join(plan.ConnectionEnv, ", ")))
	if plan.All {
		_, _ = fmt.Fprintf(w, "retries at most %d failed jobs\n", plan.Cap)
	}
}

// runAppsQueuesRetry implements "apps queues retry <app> <queue>".
func runAppsQueuesRetry(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var database, prefix, jobID string
	var all, preview, yes bool
	var timeout time.Duration
	var outcome *queueRetryOutcome
	cmd := apiCmd{
		label: "apps queues retry", usage: appsQueuesUsage, args: 2,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&jobID, "job", "", "retry this one failed job")
			fs.BoolVar(&all, "all", false, "retry the failed jobs of the queue, up to the server's cap")
			fs.StringVar(&database, "database", "", "linked database (needed when the app links several)")
			fs.StringVar(&prefix, "prefix", "", "queue key prefix (default bull)")
			fs.BoolVar(&preview, "preview", false, "show the command and start nothing")
			fs.BoolVar(&yes, "yes", false, "do not ask before retrying all")
			fs.DurationVar(&timeout, "timeout", 5*time.Minute, "how long to wait for the run")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			app, queue := pos[0], pos[1]
			if all == (jobID != "") {
				return nil, nil, newValidationError("give exactly one of --job ID or --all")
			}
			data, err := c.AppQueues(ctx, app, database, "")
			if err != nil {
				return nil, nil, err
			}
			if !hasQueue(data, queue, prefix) {
				return nil, nil, missingQueueError(data, queue)
			}
			name, keyPrefix, err := queueDatabase(data, queue, prefix)
			if err != nil {
				return nil, nil, err
			}
			if all && !yes && !preview {
				question := fmt.Sprintf("Retry the failed jobs of %s", sanitizeServerText(queue))
				if err := confirmAction(os.Stdin, stderr, question, false, "--yes"); err != nil {
					return nil, nil, err
				}
			}
			plan, err := c.RetryAppQueue(ctx, app, name, queue, apiclient.AppQueueRetryRequest{JobID: jobID, All: all, Prefix: keyPrefix, Preview: preview})
			if err != nil {
				return nil, nil, err
			}
			if preview {
				return plan, func(w io.Writer) { printQueueRetryCommand(w, plan) }, nil
			}
			o, err := waitQueueRetry(ctx, c, plan.RunID, timeout)
			if err != nil {
				return nil, nil, err
			}
			outcome = &o
			return o, func(w io.Writer) {
				printQueueRetry(w, o)
				if o.Result == "library_missing" {
					printQueueRetryCommand(w, plan)
				}
			}, nil
		},
	}
	code := runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
	if code == exitOK && outcome != nil && !outcome.ok() {
		return exitCheckFailed
	}
	return code
}

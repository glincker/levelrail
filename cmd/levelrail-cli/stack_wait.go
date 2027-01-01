package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	stackWaitUsage = "[--wait] [--timeout D]"
	// stackWaitAttemptPage is far more deploys than can start between the snapshot and the lookup.
	stackWaitAttemptPage = 20
)

type stackWaitFlags struct {
	on      *bool
	timeout *time.Duration
	// prior is each existing service's newest deploy before this one, so an old result is never reported.
	prior map[string]string
}

// bindStackWaitFlags is --wait for the stack deploy commands; the pause and default limit come from the apply wait env.
func bindStackWaitFlags(fs *flag.FlagSet) *stackWaitFlags {
	// ref: 206b852550e6
	return &stackWaitFlags{
		on:      fs.Bool("wait", false, "wait until every service of this deploy is running; exit 5 if one fails, is stopped or times out"),
		timeout: fs.Duration("timeout", 0, "how long --wait polls (default from "+applyWaitTimeoutEnv+", else 5m)"),
	}
}

// snapshot must run before the deploy. An empty app means the server picks a new name, so nothing is there yet.
func (wf *stackWaitFlags) snapshot(client *apiclient.Client, app string) error {
	if !*wf.on || app == "" {
		return nil
	}
	ctx := context.Background()
	apps, err := client.ListAppStatuses(ctx)
	if err != nil {
		return fmt.Errorf("read the services of %q before the deploy: %w", app, err)
	}
	wf.prior = map[string]string{}
	for _, a := range apps {
		if a.Name != app && !strings.HasPrefix(a.Name, app+"-") {
			continue
		}
		rows, _, err := client.ListDeployAttemptsPage(ctx, a.Name, apiclient.DeployAttemptFilter{Limit: 1})
		if err != nil {
			return fmt.Errorf("read the last deploy of %q: %w", a.Name, err)
		}
		wf.prior[a.Name] = ""
		if len(rows) > 0 {
			wf.prior[a.Name] = rows[0].ID
		}
	}
	return nil
}

// stackAttemptID picks this deploy's attempt from rows (newest first): the first one made after prior.
// A service that did not exist before may still have rows of a deleted namesake, so there the newest counts.
func stackAttemptID(rows []deployAttemptResource, prior string, existed bool) string {
	if len(rows) == 0 || (existed && rows[0].ID == prior) {
		return ""
	}
	if existed {
		for i, r := range rows {
			if r.ID == prior {
				return rows[i-1].ID
			}
		}
	}
	return rows[0].ID
}

// stackServiceWait follows one service's attempt; attemptID is empty until the attempt is found.
type stackServiceWait struct {
	attemptID string
	result    appWaitResult
	done      bool
}

func (s *stackServiceWait) poll(ctx context.Context, client *apiclient.Client, wf *stackWaitFlags) error {
	name := s.result.App
	if s.attemptID == "" {
		rows, _, err := client.ListDeployAttemptsPage(ctx, name, apiclient.DeployAttemptFilter{Limit: stackWaitAttemptPage})
		if err != nil {
			return err
		}
		prior, existed := wf.prior[name]
		if s.attemptID = stackAttemptID(rows, prior, existed); s.attemptID == "" {
			return nil
		}
	}
	attempt, err := client.GetDeploy(ctx, name, s.attemptID)
	if err != nil {
		return err
	}
	var conds []conditionResource
	if attempt.Outcome == "" {
		if conds, err = client.GetDeployStatus(ctx, name); err != nil {
			return err
		}
	}
	o := computeRolloutOutcome(attempt, conds)
	s.result.Label = attempt.Outcome
	if s.result.Label == "" {
		s.result.Label = o.state
	}
	switch {
	case o.state == "succeeded":
		s.result.State, s.done = waitStateRunning, true
	case attempt.Outcome == apiclient.DeployOutcomeStopped:
		s.result.State, s.done = waitStateStopped, true
	case o.state == "failed":
		s.result.State, s.done = waitStateFailed, true
	}
	if s.done && s.result.State != waitStateRunning {
		s.result.Message = o.reason
		if o.condition != nil {
			s.result.Reason, s.result.Message = o.condition.Reason, o.condition.Message
		} else if s.result.Message == "" {
			s.result.Message = attempt.Error
		}
	}
	return nil
}

// waitForStack polls each service's own attempt until all have ended or the timeout is over.
func waitForStack(client *apiclient.Client, wf *stackWaitFlags, names []string, lookupEnv func(string) (string, bool)) []appWaitResult {
	timeout := *wf.timeout
	if timeout <= 0 {
		timeout = durationFromEnv(lookupEnv, applyWaitTimeoutEnv, applyWaitTimeoutDefault)
	}
	interval := durationFromEnv(lookupEnv, applyWaitIntervalEnv, applyWaitIntervalDefault)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	waits := make([]stackServiceWait, len(names))
	for i, n := range names {
		waits[i].result = appWaitResult{App: n, State: waitStateTimeout, Label: "without a deploy record"}
	}
	for {
		left := 0
		for i := range waits {
			if waits[i].done {
				continue
			}
			// A failed read is retried; the last error is kept for the timeout line.
			if err := waits[i].poll(ctx, client, wf); err != nil && ctx.Err() == nil {
				waits[i].result.Label = "unknown (" + err.Error() + ")"
			}
			if !waits[i].done {
				left++
			}
		}
		if left == 0 || planPollSleep(ctx, interval) != nil {
			break
		}
	}
	out := make([]appWaitResult, len(waits))
	for i := range waits {
		out[i] = waits[i].result
	}
	return out
}

// printStackNextSteps names the commands for each service that did not come up.
func printStackNextSteps(w io.Writer, prog string, waited []appWaitResult) {
	for _, r := range waited {
		if r.State != waitStateFailed && r.State != waitStateTimeout {
			continue
		}
		_, _ = fmt.Fprintf(w, "\nnext for %[2]s:\n  %[1]s apps logs %[2]s\n  %[1]s apps diagnose %[2]s\n  %[1]s apps restart %[2]s\n", prog, r.App)
	}
}

// renderStackWait waits on the deployed services, then prints the result with their outcomes.
func renderStackWait(client *apiclient.Client, wf *stackWaitFlags, services []apiclient.AppResource, result any, of outputFlags, jsonOut bool, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), human func(), after ...func([]appWaitResult)) int {
	names := make([]string, len(services))
	for i, s := range services {
		names[i] = s.Name
	}
	call := cliCall{client: client, jsonOut: jsonOut, of: of, stdout: stdout, stderr: stderr}
	if !jsonOut {
		_, _ = fmt.Fprintf(stderr, "waiting for %d service(s)\n", len(names))
	}
	waited := waitForStack(client, wf, names, lookupEnv)
	for _, f := range after {
		f(waited)
	}
	out := struct {
		Result any             `json:"result"`
		Wait   []appWaitResult `json:"wait"`
	}{result, waited}
	rc := call.render(out, func() {
		human()
		printWaitResults(stdout, waited)
		printStackNextSteps(stdout, filepath.Base(os.Args[0]), waited)
	})
	if rc != exitOK {
		return rc
	}
	for _, r := range waited {
		if r.State != waitStateRunning {
			return exitDeployFailed
		}
	}
	return exitOK
}

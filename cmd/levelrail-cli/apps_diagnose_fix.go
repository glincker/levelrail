package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/kit/untrusted"
)

// diagnoseFixResult is "apps diagnose --fix" in machine output.
type diagnoseFixResult struct {
	App         string                  `json:"app"`
	Explanation string                  `json:"explanation,omitempty"`
	Fix         *apiclient.DiagnosisFix `json:"fix"`
	Applied     bool                    `json:"applied"`
	Redeployed  bool                    `json:"redeployed"`
	DeployID    string                  `json:"deploy_id,omitempty"`
	Status      string                  `json:"status,omitempty"`
	URL         string                  `json:"url,omitempty"`
	Fixed       bool                    `json:"fixed"`
	NextCommand string                  `json:"next_command,omitempty"`
	Healthy     bool                    `json:"healthy"`
}

type diagnoseFixRun struct {
	client         *Client
	prog, app      string
	deployFlag     string
	inputs         map[string]string
	yes            bool
	timeout        time.Duration
	stdout, stderr io.Writer
	jsonOut        bool
	of             outputFlags
}

func (r *diagnoseFixRun) say(format string, a ...any) {
	// ref: c59fc729566f
	if !r.jsonOut {
		_, _ = fmt.Fprintf(r.stderr, format+"\n", a...)
	}
}

// finish prints the one result document and, for a person, the one closing line.
func (r *diagnoseFixRun) finish(res diagnoseFixResult, code int, closing func()) int {
	if c := writeResult(r.stdout, r.stderr, r.of, res, closing); c != exitOK {
		return c
	}
	return code
}

func (r *diagnoseFixRun) run(ctx context.Context, d diagnosisResource) int {
	res := diagnoseFixResult{App: r.app, Explanation: d.Explanation}
	// The server answers a healthy app with no evidence at all, which is not "no fix".
	if d.Confidence == "none" && len(d.Causes) == 0 && len(d.MatchedSignals) == 0 && d.Failure == nil {
		res.Healthy = true
		return r.finish(res, exitOK, func() { _, _ = fmt.Fprintf(r.stdout, "nothing to fix: %s is healthy\n", r.app) })
	}
	what := d.Explanation
	if what == "" && len(d.Causes) > 0 {
		what = d.Causes[0].Title
	}
	if what != "" {
		r.say("What is wrong: %s", untrusted.Clean(what))
	}
	fix, ok := pickDeployFix(d)
	if !ok {
		return r.noFix(res, d)
	}
	res.Fix = &fix
	if err := checkFixInputs(r.prog, r.app, fix.N, fix, r.inputs); err != nil {
		return reportError(r.stdout, r.stderr, r.jsonOut, err)
	}

	offer := &deployFixOffer{prog: r.prog, app: r.app, deployID: d.DeployAttemptID, fix: fix}
	var blocked error
	if fix.Redeploy {
		id := offer.deployID
		if id == "" {
			id = "latest"
		}
		if dep, err := r.client.GetDeploy(ctx, r.app, id); err == nil {
			offer.deployID = dep.ID
			offer.buildFailed = dep.Failure != nil && deployFixBuildCodes[dep.Failure.Code]
		}
		blocked = offer.canRedeploy(ctx, r.client)
	}
	redeploy := fix.Redeploy && blocked == nil

	again := r.prog + " apps diagnose " + r.app
	if r.deployFlag != "" {
		again += " --deploy " + r.deployFlag
	}
	again += " --fix --yes"
	if len(r.inputs) > 0 {
		again += " (with the same --input values)"
	}
	if !r.jsonOut {
		_, _ = fmt.Fprintf(r.stderr, "Fix: %s\n", untrusted.Clean(fix.Label))
		offer.printChanges(r.stderr)
	}
	question := "Apply?"
	switch {
	case redeploy:
		r.say("Then %s is redeployed and followed until it is healthy or fails.", r.app)
		question = "Apply and redeploy?"
	case blocked != nil:
		r.say("The change is saved but %s is not redeployed from here: %v.", r.app, blocked)
		question = "Apply without redeploying?"
	default:
		r.say("No redeploy is needed.")
	}

	if !r.yes {
		if !deployFixAsks(stdinSource, r.yes, r.jsonOut) {
			res.NextCommand = again
			return r.finish(res, exitOK, func() {
				_, _ = fmt.Fprintf(r.stderr, "preview only, nothing changed. Apply it with: %s\n", again)
			})
		}
		if !askYes(bufio.NewReader(stdinSource), r.stderr, question) {
			res.NextCommand = again
			return r.finish(res, exitOK, func() {
				_, _ = fmt.Fprintf(r.stderr, "nothing changed, apply it later with: %s\n", again)
			})
		}
		// The answer may come long after the diagnosis.
		if redeploy {
			if err := offer.canRedeploy(ctx, r.client); err != nil {
				return reportError(r.stdout, r.stderr, r.jsonOut, fmt.Errorf("nothing changed: %w", err))
			}
		}
	}

	if !redeploy {
		if _, err := r.client.ApplyDiagnosisFix(ctx, r.app, offer.deployID, fix, r.inputs, false); err != nil {
			return reportError(r.stdout, r.stderr, r.jsonOut, fmt.Errorf("apply fix to %q: %w", r.app, err))
		}
		res.Applied = true
		if blocked == nil {
			res.Fixed = true
			return r.finish(res, exitOK, func() {
				_, _ = fmt.Fprintf(r.stderr, "fixed: the change is saved on %s, no redeploy needed\n", r.app)
			})
		}
		res.NextCommand = fmt.Sprintf("%s apps deploy %s --latest", r.prog, r.app)
		return r.finish(res, exitDeployNotHealthy, func() {
			_, _ = fmt.Fprintf(r.stderr, "not fixed yet: the change is saved, deploy it with: %s (or \"%s up\" from the project folder)\n", res.NextCommand, r.prog)
		})
	}

	id, saved, err := offer.saveAndRedeploy(ctx, r.client, r.inputs, nil, r.stderr)
	if err != nil {
		if saved {
			err = fmt.Errorf("the fix was saved on %q but the redeploy did not start: %w", r.app, err)
		} else {
			err = fmt.Errorf("apply fix to %q: %w", r.app, err)
		}
		return reportError(r.stdout, r.stderr, r.jsonOut, err)
	}
	res.Applied, res.Redeployed = true, true
	// Never read the failed attempt's status as the result of the new one.
	if id == offer.deployID {
		res.NextCommand = fmt.Sprintf("%s apps deploys show %s", r.prog, r.app)
		return r.finish(res, exitDeployTimeout, func() {
			_, _ = fmt.Fprintf(r.stderr, "not confirmed: a redeploy was requested, check it with: %s\n", res.NextCommand)
		})
	}
	res.DeployID = id
	up := upResult{App: r.app, DeployID: id}
	if err := waitUpDeploy(ctx, r.client, &up, r.timeout, r.stderr, r.jsonOut); err != nil {
		res.NextCommand = followHint(r.prog, r.app, id)
		return r.finish(res, exitDeployTimeout, func() {
			_, _ = fmt.Fprintf(r.stderr, "not confirmed: deploy %s could not be followed (%v), follow it with: %s\n", id, err, res.NextCommand)
		})
	}
	res.DeployID, res.Status, res.URL = up.DeployID, up.Status, up.URL
	res.Fixed = up.Status == apiclient.DeployOutcomeHealthy
	if !res.Fixed {
		res.NextCommand = fmt.Sprintf("%s apps diagnose %s --deploy %s --fix", r.prog, r.app, up.DeployID)
		if up.Status == "timeout" {
			res.NextCommand = followHint(r.prog, r.app, up.DeployID)
		}
	}
	return r.finish(res, upWaitExit(up.Status), func() {
		printUpWaitVerdict(r.stderr, r.prog, &up)
		switch {
		case !res.Fixed:
			_, _ = fmt.Fprintf(r.stderr, "not fixed: deploy %s is %s, next: %s\n", up.DeployID, up.Status, res.NextCommand)
		case res.URL != "":
			_, _ = fmt.Fprintf(r.stdout, "fixed: %s is live at %s\n", r.app, res.URL)
		default:
			_, _ = fmt.Fprintf(r.stdout, "fixed: %s is healthy, it has no public URL\n", r.app)
		}
	})
}

// noFix explains what was found and names the next command, never a bare "no fix".
func (r *diagnoseFixRun) noFix(res diagnoseFixResult, d diagnosisResource) int {
	res.NextCommand = fmt.Sprintf("%s apps logs %s --level error --since 1h", r.prog, r.app)
	if envs := connectEnvNames(d); len(envs) > 0 {
		res.NextCommand = fmt.Sprintf("%s apps connect %s <database> --env-var %s", r.prog, r.app, envs[0])
	}
	return r.finish(res, exitDeployNotHealthy, func() {
		if s := strings.TrimSpace(d.Suggestion); s != "" {
			_, _ = fmt.Fprintln(r.stderr, untrusted.Clean(s))
		}
		printDiagnosisCauses(r.stderr, d)
		_, _ = fmt.Fprintf(r.stderr, "no fix can be applied from here, next: %s\n", res.NextCommand)
	})
}

package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// templateDeployOutput is the deploy result plus what its first login page said.
type templateDeployOutput struct {
	apiclient.ComposeDeployResult
	FirstAnswer *apiclient.FirstAnswer `json:"first_answer,omitempty"`
}

// templateLandingService matches the web form (web/src/lib/templateLanding.ts); ok is false when there is nothing to open.
func templateLandingService(result apiclient.ComposeDeployResult) (apiclient.AppResource, bool) {
	// ref: f86b65fd50f6
	var landing *apiclient.AppResource
	for i := range result.Services {
		s := &result.Services[i]
		if result.Setup != nil && s.Name == result.Setup.Service {
			landing = s
			break
		}
		if landing == nil && len(s.Domains) > 0 {
			landing = s
		}
	}
	if landing == nil && len(result.Services) > 0 {
		landing = &result.Services[0]
	}
	if landing == nil || (landing.Port <= 0 && len(landing.Domains) == 0) {
		return apiclient.AppResource{}, false
	}
	return *landing, true
}

// renderTemplateDeployWait waits for the services, then for the first answer. A silent login page does not change the exit code.
func renderTemplateDeployWait(client *apiclient.Client, wf *stackWaitFlags, result apiclient.ComposeDeployResult, installedAt time.Time, of outputFlags, jsonOut bool, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), human func()) int {
	out := &templateDeployOutput{ComposeDeployResult: result}
	return renderStackWait(client, wf, result.Services, out, of, jsonOut, stdout, stderr, lookupEnv, func() {
		human()
		printFirstAnswer(stdout, out.FirstAnswer)
	}, func(waited []appWaitResult) {
		landing, ok := templateLandingService(result)
		if !ok {
			return
		}
		for _, r := range waited {
			if r.State != waitStateRunning {
				return
			}
		}
		if !jsonOut {
			_, _ = fmt.Fprintf(stderr, "waiting for the first answer from %s\n", landing.Name)
		}
		out.FirstAnswer = waitFirstAnswer(client, wf, landing.Name, installedAt, lookupEnv)
	})
}

// waitFirstAnswer polls until the app answers, cannot be checked, or the wait timeout is over.
func waitFirstAnswer(client *apiclient.Client, wf *stackWaitFlags, app string, installedAt time.Time, lookupEnv func(string) (string, bool)) *apiclient.FirstAnswer {
	timeout := *wf.timeout
	if timeout <= 0 {
		timeout = durationFromEnv(lookupEnv, applyWaitTimeoutEnv, applyWaitTimeoutDefault)
	}
	interval := durationFromEnv(lookupEnv, applyWaitIntervalEnv, applyWaitIntervalDefault)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var last *apiclient.FirstAnswer
	for {
		res, err := client.GetAppFirstAnswer(ctx, app, installedAt)
		switch {
		case err == nil:
			last = &res
			if res.Status == apiclient.FirstAnswerAnswered {
				return last
			}
		case ctx.Err() == nil:
			last = &apiclient.FirstAnswer{Service: app, Detail: err.Error()}
		}
		if planPollSleep(ctx, interval) != nil {
			return last
		}
	}
}

func printFirstAnswer(w io.Writer, a *apiclient.FirstAnswer) {
	switch {
	case a == nil:
	case a.Status == apiclient.FirstAnswerAnswered:
		_, _ = fmt.Fprintf(w, "first answer: %s%s answered after %ds\n", a.Service, sanitizeServerText(a.Path), (a.TookMs+500)/1000)
	default:
		reason := sanitizeServerText(a.Detail)
		if reason == "" {
			reason = "no reason given"
		}
		_, _ = fmt.Fprintf(w, "first answer: %s has not answered yet (%s)\n", a.Service, reason)
	}
}

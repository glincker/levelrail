package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	mailCertPollEvery   = 3 * time.Second
	mailCertDefaultWait = 20 * time.Minute
)

var mailCertChangeLabels = map[string]string{
	"certificate":        "certificate",
	"web_address":        "web address of the mail app (opens webmail there)",
	"public_certs":       "free certificates for every domain on this server",
	"stored_certificate": "stored certificate of the mail host",
	"auto_renew":         "automatic renewal",
	"system_mail":        "certificate that system mail trusts",
	"restart":            "restart of the mail server",
}

func printMailCertRenewal(w io.Writer, r apiclient.MailCertRenewal) {
	// ref: 6c02ac212101
	if !r.Supported {
		_, _ = fmt.Fprintln(w, "automatic renewal: not available, this server has no master key")
		return
	}
	state := "off"
	if r.AutoRenew {
		state = "on"
	}
	_, _ = fmt.Fprintf(w, "automatic renewal: %s\n", state)
	if r.NextRenewalAt != nil {
		_, _ = fmt.Fprintf(w, "next renewal: %s\n", r.NextRenewalAt.Format(time.RFC3339))
	}
	if r.Phase == "scheduled" && r.NextTryAt != nil {
		_, _ = fmt.Fprintf(w, "new certificate: waits for the restart window, %s\n", r.NextTryAt.Format(time.RFC3339))
	}
	if r.Failure != "" {
		_, _ = fmt.Fprintf(w, "last problem: %s\n", mailCertFailure(r))
		if r.NextTryAt != nil && r.AutoRenew {
			_, _ = fmt.Fprintf(w, "next try: %s\n", r.NextTryAt.Format(time.RFC3339))
		}
	}
	printMailCertLeft(w, r)
}

func printMailCertLeft(w io.Writer, r apiclient.MailCertRenewal) {
	for _, l := range r.LeftOn {
		_, _ = fmt.Fprintf(w, "stays on: %s\n  %s\n", safeTerminalText(l.Detail), safeTerminalText(l.Command))
	}
}

func mailCertFailure(r apiclient.MailCertRenewal) string {
	s := r.Failure
	if r.FailureDetail != "" {
		s += " " + r.FailureDetail
	}
	return safeTerminalText(s + " " + r.FailureNext)
}

func printMailCertPlan(w io.Writer, p apiclient.MailCertPlan) {
	_, _ = fmt.Fprintf(w, "app: %s\nmail host: %s\n", p.App, p.Hostname)
	for _, c := range p.Checks {
		if c.State == "pass" || c.State == "skipped" {
			continue
		}
		_, _ = fmt.Fprintf(w, "%s: %s %s\n", c.State, safeTerminalText(c.Detail), safeTerminalText(c.Fix))
	}
	if p.Email != "" {
		_, _ = fmt.Fprintf(w, "contact for the certificate authority: %s\n", safeTerminalText(p.Email))
	}
	if len(p.Changes) == 0 {
		_, _ = fmt.Fprintln(w, "nothing changes")
	}
	for _, c := range p.Changes {
		label := mailCertChangeLabels[c.Code]
		if label == "" {
			label = c.Code
		}
		before := c.Before
		if before == "" {
			before = "none"
		}
		_, _ = fmt.Fprintf(w, "change: %s: %s -> %s\n", label, safeTerminalText(before), safeTerminalText(c.After))
	}
}

// runMailCertObtain shows the plan, asks, starts the run and follows it to its end.
func runMailCertObtain(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var req apiclient.MailCertObtainRequest
	var noRenew, dryRun, yes, portOpen bool
	var wait time.Duration
	const name = "mail cert obtain"
	c, code, ok := parseDBAccess(prog, name, name+" [--app name] [--no-auto-renew] [--restart-now] [--dry-run] [--yes]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&req.App, "app", "", "mail app when several are installed")
		fs.BoolVar(&noRenew, "no-auto-renew", false, "switch automatic renewal off; when it is already off, get a certificate once")
		fs.BoolVar(&req.RestartNow, "restart-now", false, "restart the mail server now even outside APP_MAIL_RESTART_WINDOW")
		fs.StringVar(&req.Email, "email", "", "contact address for the certificate authority, used when free certificates are first switched on")
		fs.BoolVar(&portOpen, "port-80-open", false, "go on although this server cannot reach its own port 80, because you know it is open")
		fs.BoolVar(&dryRun, "dry-run", false, "show the checks and changes only")
		fs.BoolVar(&yes, "yes", false, "start without the y/N question; the password is still asked")
		fs.DurationVar(&wait, "wait", mailCertDefaultWait, "how long to wait for the result; 0 returns at once")
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	renew := !noRenew
	req.AutoRenew = &renew
	if portOpen {
		req.Acknowledge = []string{"ports"}
	}
	plan, err := c.client.PlanMailCert(ctx, req)
	if err != nil {
		return c.fail(fmt.Errorf("%s: %w", name, err))
	}
	if dryRun {
		return c.result(plan, func() { printMailCertPlan(stdout, plan) })
	}
	printMailCertPlan(stderr, plan)
	for _, ch := range plan.Checks {
		if ch.State == "fail" && (ch.Code != "ports" || !portOpen) {
			return c.fail(newValidationError("%s: %s", name, safeTerminalText(ch.Detail+" "+ch.Fix)))
		}
	}
	if err := confirmAction(stdinSource, stderr, "Change the mail certificate of "+plan.App, yes, "--yes"); err != nil {
		return c.fail(err)
	}
	req.App, req.PlanHash = plan.App, plan.PlanHash
	res, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.MailCertObtainResult, error) {
		req.StepUp = p
		return c.client.ObtainMailCert(ctx, req)
	})
	if err != nil {
		return c.fail(fmt.Errorf("%s: %w", name, err))
	}
	if !res.Renewal.Pending || wait <= 0 {
		return c.result(res, func() { _, _ = fmt.Fprintln(stdout, res.Message) })
	}
	_, _ = fmt.Fprintln(stderr, res.Message)
	wctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	st, err := followMailCertRun(wctx, c.client, plan.App, res.RunID, mailCertPollEvery)
	if err != nil {
		printMailCertLeft(stderr, st.Renewal)
		return c.fail(fmt.Errorf("%s: %w", name, err))
	}
	return c.result(st, func() {
		if st.Renewal.Phase == "scheduled" {
			at := ""
			if st.Renewal.NextTryAt != nil {
				at = " at " + st.Renewal.NextTryAt.Format(time.RFC3339)
			}
			_, _ = fmt.Fprintf(stdout, "The certificate is here. It is installed when the restart window opens%s.\n", at)
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s now serves a trusted certificate until %s.\n", st.Hostname, st.NotAfter)
		if st.Renewal.AutoRenew {
			_, _ = fmt.Fprintln(stdout, "It is renewed by itself.")
		}
		printMailCertLeft(stdout, st.Renewal)
	})
}

// followMailCertRun reads the status until the run with runID has ended or waits for the restart window.
func followMailCertRun(ctx context.Context, client *Client, app, runID string, every time.Duration) (apiclient.MailCertStatus, error) {
	for {
		st, err := client.MailCertStatus(ctx, app)
		switch {
		case ctx.Err() != nil:
			return st, errors.New("still running, look again with mail cert status")
		case err != nil:
			return st, err
		case st.Renewal.RunID != runID:
			return st, errors.New("another change replaced this one, look at mail cert status")
		case st.Renewal.Phase == "failed":
			return st, errors.New(mailCertFailure(st.Renewal))
		case st.Renewal.Phase == "scheduled", st.Renewal.Phase == "installed" && !st.Renewal.Pending:
			return st, nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}

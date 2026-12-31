package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const mailDeliveryUsageLines = `  %[1]s mail delivery [--app name]                why queued mail does not leave, grouped by cause
  %[1]s mail delivery check [--app name]          check DNS records, reverse name, port 25 and block lists now
  %[1]s mail queue retry --cause C [--ids 1,2] [--sender-domain D] [--include-last-try] [--wait 2m]   send the mail of one cause again
  %[1]s mail queue drop --ids 1,2 [--dry-run] [--yes]   give up on messages; each sender gets a failure notice (asks your password)
`

// mailFollowEvery is how often --wait reads the queue again.
const mailFollowEvery = 10 * time.Second

func runMailDelivery(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 7954f003753e
	label, check := "mail delivery", false
	if len(args) > 0 {
		switch args[0] {
		case "check":
			label, check, args = "mail delivery check", true, args[1:]
		}
	}
	var app string
	c, code, ok := parseDBAccess(prog, label, label+" [--app name]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&app, "app", "", "mail app when several are installed")
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	if check {
		res, err := c.client.CheckMailDelivery(ctx, app)
		if err != nil {
			return c.fail(fmt.Errorf("%s: %w", label, err))
		}
		return c.result(res, func() { printMailChecks(stdout, prog, res) })
	}
	res, err := c.client.MailDelivery(ctx, app, nil)
	if err != nil {
		return c.fail(fmt.Errorf("%s: the queue could not be read: %w", label, err))
	}
	return c.result(res, func() { printMailDelivery(stdout, prog, res) })
}

func printMailDelivery(out io.Writer, prog string, d apiclient.MailDelivery) {
	q := d.Queue
	more := ""
	if q.Truncated {
		more = " or more"
	}
	_, _ = fmt.Fprintf(out, "%s: %d%s queued, %d stuck, %d on hold, %d being sent\n", safeTerminalText(d.App), q.Total, more, q.Stuck, q.Held, q.Sending)
	for _, g := range q.Groups {
		domains := make([]string, 0, len(g.Domains))
		ids := make([]string, 0, len(g.Messages))
		for _, dc := range g.Domains {
			domains = append(domains, fmt.Sprintf("%s (%d)", safeTerminalText(dc.Domain), dc.Count))
		}
		for _, m := range g.Messages {
			ids = append(ids, strconv.FormatInt(m.ID, 10))
		}
		_, _ = fmt.Fprintf(out, "\n%d stuck: %s [%s]\n  to: %s\n  ids: %s\n", g.Count, safeTerminalText(g.Summary), g.Cause, strings.Join(domains, ", "), strings.Join(ids, ","))
		if len(g.Messages) > 0 {
			_, _ = fmt.Fprintf(out, "  answer: %s\n", safeTerminalText(g.Messages[0].Answer))
		}
		if g.LastTry > 0 {
			_, _ = fmt.Fprintf(out, "  last try: %d of them go back to the sender after one more failure\n", g.LastTry)
		}
		_, _ = fmt.Fprintf(out, "  next: %s\n", safeTerminalText(g.NextStep))
		if g.RetryAt != nil {
			_, _ = fmt.Fprintf(out, "  sent again already, next retry from %s\n", g.RetryAt.Local().Format(time.RFC3339))
		}
	}
	for _, b := range d.Broken {
		_, _ = fmt.Fprintf(out, "\nwas right, now wrong: %s %s: %s\n", b.ID, safeTerminalText(b.Target), safeTerminalText(b.Message))
	}
	if d.Check == nil {
		_, _ = fmt.Fprintf(out, "\nno check has run yet: %s mail delivery check\n", prog)
		return
	}
	_, _ = fmt.Fprintln(out)
	printMailChecks(out, prog, *d.Check)
}

func printMailChecks(out io.Writer, prog string, c apiclient.MailDeliveryCheck) {
	_, _ = fmt.Fprintf(out, "checked at %s\n", c.CheckedAt.Local().Format(time.RFC3339))
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "CHECK\tTARGET\tSTATUS\tDETAIL")
	for _, it := range c.Checks {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.ID, safeTerminalText(it.Target), it.Status, safeTerminalText(it.Message))
	}
	_ = tw.Flush()
	for _, it := range c.Checks {
		if it.ID == "reverse_name" && it.Set != "" {
			_, _ = fmt.Fprintf(out, "set the reverse name of %s to: %s\n", safeTerminalText(it.Target), safeTerminalText(it.Set))
		}
		if it.Where != "" {
			_, _ = fmt.Fprintf(out, "  %s\n", safeTerminalText(it.Where))
		}
	}
	if c.Partial {
		_, _ = fmt.Fprintln(out, "not every sending domain was checked (setting mail.delivery_check_domains)")
	}
	for _, f := range c.Fixes {
		_, _ = fmt.Fprintf(out, "fix the DNS records of %s: %s\n", safeTerminalText(f.Domain), mailDNSPlanCommand(prog, f))
	}
}

// mailDNSPlanCommand is the existing plan command with the values the check found.
func mailDNSPlanCommand(prog string, s apiclient.MailDNSFix) string {
	cmd := prog + " mail dns plan " + s.Domain
	if len(s.Only) > 0 {
		cmd += " --only " + strings.Join(s.Only, ",")
	}
	if s.MailHost != "" {
		cmd += " --host " + s.MailHost
	}
	if s.IPv4 != "" {
		cmd += " --ipv4 " + s.IPv4
	}
	if s.IPv6 != "" {
		cmd += " --ipv6 " + s.IPv6
	}
	if s.DKIMSelector != "" && s.DKIMPublicKey != "" {
		cmd += " --dkim-selector " + s.DKIMSelector + " --dkim-key-file <file with: " + s.DKIMPublicKey + ">"
	}
	return safeTerminalText(cmd)
}

func parseQueueIDFlag(raw string) ([]int64, error) {
	var out []int64
	for _, s := range splitList(raw) {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("--ids: %q is not a queue id", s)
		}
		out = append(out, n)
	}
	return out, nil
}

func runMailQueueRetry(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "mail queue retry"
	var req apiclient.MailQueueRetryRequest
	var ids string
	var idsGiven bool
	var wait time.Duration
	c, code, ok := parseDBAccess(prog, label, label+" --cause C [--ids 1,2] [--include-last-try] [--wait 2m] [--app name]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&req.App, "app", "", "mail app when several are installed")
		fs.StringVar(&req.Cause, "cause", "", "cause shown by mail delivery, such as reverse_name")
		fs.Func("ids", "only these queue ids of that cause", func(v string) error {
			ids, idsGiven = v, true
			return nil
		})
		fs.StringVar(&req.SenderDomain, "sender-domain", "", "only mail from this domain, for example after its records were fixed")
		fs.BoolVar(&req.IncludeLastTry, "include-last-try", false, "also send messages that go back to the sender after one more failure")
		fs.DurationVar(&wait, "wait", 0, "watch the messages for this long, for example 2m")
	})
	if !ok {
		return code
	}
	if req.Cause == "" {
		return c.fail(fmt.Errorf("%s: --cause is required, see %s mail delivery", label, prog))
	}
	var err error
	if req.IDs, err = parseQueueIDFlag(ids); err != nil {
		return c.fail(fmt.Errorf("%s: %w", label, err))
	}
	// Without this an empty list would mean every message of the cause.
	if idsGiven && len(req.IDs) == 0 {
		return c.fail(fmt.Errorf("%s: --ids names no queue id", label))
	}
	ctx := context.Background()
	res, err := c.client.RetryMailQueue(ctx, req)
	if err != nil {
		return c.fail(fmt.Errorf("%s: %w", label, err))
	}
	out := struct {
		apiclient.MailQueueRetryResult
		Follow *apiclient.MailDeliveryFollow `json:"follow,omitempty"`
	}{MailQueueRetryResult: res}
	var followErr error
	if wait > 0 {
		out.Follow, followErr = followMailRetry(ctx, c.client, res, wait)
	}
	return c.result(out, func() {
		_, _ = fmt.Fprintf(stdout, "%s: %d messages are sent again now\n", safeTerminalText(res.App), res.Changed)
		if n := res.SkippedHeld + res.SkippedLastTry + res.SkippedChanged + res.SkippedRecent; n > 0 {
			_, _ = fmt.Fprintf(stdout, "left alone: %d on hold, %d on their last try, %d changed since, %d sent again a short while ago\n", res.SkippedHeld, res.SkippedLastTry, res.SkippedChanged, res.SkippedRecent)
		}
		switch f := out.Follow; {
		case followErr != nil:
			_, _ = fmt.Fprintf(stdout, "what became of them could not be read: %s\n", safeTerminalText(followErr.Error()))
		case f != nil:
			_, _ = fmt.Fprintf(stdout, "%d left the queue, %d failed again, %d still being sent or waiting\n", f.Left, f.Failed, f.Sending+f.Waiting)
		}
	})
}

// followMailRetry reads only the messages of this retry until each has an outcome or the time is over.
func followMailRetry(ctx context.Context, client *Client, res apiclient.MailQueueRetryResult, wait time.Duration) (*apiclient.MailDeliveryFollow, error) {
	end := time.Now().Add(wait)
	for {
		time.Sleep(min(mailFollowEvery, max(0, time.Until(end))))
		d, err := client.MailDelivery(ctx, res.App, res.IDs)
		if err != nil {
			return nil, err
		}
		if d.Follow == nil {
			return nil, errors.New("the server sent no result")
		}
		if d.Follow.Sending+d.Follow.Waiting == 0 || !time.Now().Before(end) {
			return d.Follow, nil
		}
	}
}

func runMailQueueDrop(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "mail queue drop"
	var req apiclient.MailQueueDropRequest
	var ids string
	var dryRun, yes bool
	c, code, ok := parseDBAccess(prog, label, label+" --ids 1,2 [--dry-run] [--yes] [--app name]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&req.App, "app", "", "mail app when several are installed")
		fs.StringVar(&ids, "ids", "", "queue ids to give up on")
		fs.BoolVar(&dryRun, "dry-run", false, "show the messages and change nothing")
		fs.BoolVar(&yes, "yes", false, "give up without the y/N question; the password is still asked")
	})
	if !ok {
		return code
	}
	var err error
	if req.IDs, err = parseQueueIDFlag(ids); err != nil {
		return c.fail(fmt.Errorf("%s: %w", label, err))
	}
	if len(req.IDs) == 0 {
		return c.fail(fmt.Errorf("%s: --ids is required", label))
	}
	ctx := context.Background()
	req.DryRun = true
	plan, err := c.client.DropMailQueue(ctx, req)
	if err != nil {
		return c.fail(fmt.Errorf("%s: %w", label, err))
	}
	if dryRun {
		return c.result(plan, func() { printMailDropPlan(stdout, plan) })
	}
	printMailDropPlan(stderr, plan)
	if err := confirmAction(stdinSource, stderr, fmt.Sprintf("Give up on %d messages for good", plan.Count), yes, "--yes"); err != nil {
		return c.fail(err)
	}
	req.DryRun, req.App, req.PlanHash = false, plan.App, plan.PlanHash
	res, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.MailQueueDropResult, error) {
		req.StepUp = p
		return c.client.DropMailQueue(ctx, req)
	})
	if err != nil {
		return c.fail(fmt.Errorf("%s: %w", label, err))
	}
	return c.result(res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: gave up on %d messages, the mail server tells each sender\n", safeTerminalText(res.App), res.Changed)
	})
}

func printMailDropPlan(out io.Writer, p apiclient.MailQueueDropResult) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tTO DOMAIN\tCAUSE\tQUEUED\tATTEMPTS\tHOLD")
	for _, m := range p.Messages {
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%d\t%t\n", m.ID, safeTerminalText(m.Domain), m.Cause, m.Queued.Local().Format(time.RFC3339), m.Attempts, m.Hold)
	}
	_ = tw.Flush()
	if p.Skipped > 0 {
		_, _ = fmt.Fprintf(out, "%d of the ids are not stuck and stay as they are\n", p.Skipped)
	}
}

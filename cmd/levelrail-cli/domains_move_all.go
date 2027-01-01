package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/domainmove"
)

const (
	moveAllStatus = "status"
	moveAllResume = "resume"
	moveAllUndo   = "undo"
)

func moveAllUsage(prog string, fs *flag.FlagSet, stderr io.Writer) {
	// ref: 79f639a86148
	_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s domains move-all <old-domain> <new-domain> [--apps a,b] [--dry-run] [--yes]\n      [--allow-proxied] [--poll 3s] [--timeout 10m]\n  %[1]s domains move-all status [<id>]\n  %[1]s domains move-all resume <id>\n  %[1]s domains move-all undo <id> [--yes]\n\nMoves every app host under <old-domain> to <new-domain>: adds the new name with the same\nprotection, waits until it serves over HTTPS, updates variables, restarts, then redirects\nthe old name. Old names are never removed.\n\nFlags:\n", prog)
	fs.PrintDefaults()
}

func runDomainsMoveAll(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains move-all", "print the result as JSON to stdout and nothing else", stderr)
	apps := fs.String("apps", "", "comma separated app names, only their hosts move")
	dryRun := fs.Bool("dry-run", false, "show the plan and change nothing")
	yes := fs.Bool("yes", false, "go on without asking")
	proxied := fs.Bool("allow-proxied", false, "go on when a new name resolves to a proxy, after you checked that the proxy sends it to this server")
	poll := fs.Duration("poll", defaultWaitPoll, "how often to ask the control plane while waiting")
	timeout := fs.Duration("timeout", defaultWaitTimeout, "stop watching after this long, the move goes on in the server")
	fs.Usage = func() { moveAllUsage(prog, fs, stderr) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	verb := ""
	if len(rest) > 0 {
		verb = rest[0]
	}
	want := 2
	if verb == moveAllStatus && len(rest) == 1 {
		want = 1
	}
	if len(rest) != want {
		moveAllUsage(prog, fs, stderr)
		return exitUsage
	}
	c := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, renameError{err}) }
	emit := func(value any, plain func(), code int) int {
		if got := writeResult(stdout, stderr, of, value, plain); got != exitOK {
			return got
		}
		return code
	}
	show := func(m domainmove.Move) int {
		code := exitOK
		if m.Status != domainmove.StatusDone && m.Status != domainmove.StatusUndone && m.Status != domainmove.StatusRunning {
			code = exitCheckFailed
		}
		return emit(m, func() { printMove(stdout, m) }, code)
	}
	watch := func(m domainmove.Move) int {
		m, err := watchMove(ctx, c, m, *poll, *timeout)
		if err != nil {
			return fail(fmt.Errorf("%w. The move goes on in the server, watch it with: %s domains move-all status %s", err, prog, m.ID))
		}
		return show(m)
	}

	switch verb {
	case moveAllStatus:
		if len(rest) == 1 {
			list, err := c.ListDomainMoves(ctx)
			if err != nil {
				return fail(err)
			}
			return emit(list, func() {
				for _, m := range list.Moves {
					_, _ = fmt.Fprintf(stdout, "%s  %s -> %s  %s\n", m.ID, m.From, m.To, m.Status)
				}
			}, exitOK)
		}
		m, err := c.GetDomainMove(ctx, rest[1])
		if err != nil {
			return fail(err)
		}
		return show(m)
	case moveAllResume:
		m, err := c.ResumeDomainMove(ctx, rest[1])
		if err != nil {
			return fail(err)
		}
		return watch(m)
	case moveAllUndo:
		m, err := c.GetDomainMove(ctx, rest[1])
		if err != nil {
			return fail(err)
		}
		printDomainMoveUndoPlan(stderr, m)
		if *dryRun {
			return show(m)
		}
		if err := confirmAction(os.Stdin, stderr, "Undo the move from "+m.From+" to "+m.To, *yes, "--yes"); err != nil {
			return fail(err)
		}
		if m, err = c.UndoDomainMove(ctx, m.ID, m.UpdatedAt); err != nil {
			return fail(err)
		}
		return watch(m)
	}

	req := domainmove.PlanRequest{From: rest[0], To: rest[1]}
	for _, a := range strings.Split(*apps, ",") {
		if a = strings.TrimSpace(a); a != "" {
			req.Apps = append(req.Apps, a)
		}
	}
	plan, err := c.PlanDomainMove(ctx, req)
	if err != nil {
		return fail(err)
	}
	if *dryRun {
		return emit(plan, func() { printMovePlan(stdout, plan) }, exitOK)
	}
	printMovePlan(stderr, plan)
	if err := confirmAction(os.Stdin, stderr, "Move "+plan.From+" to "+plan.To, *yes, "--yes"); err != nil {
		return fail(err)
	}
	m, err := c.StartDomainMove(ctx, domainmove.StartRequest{From: plan.From, To: plan.To, Apps: req.Apps, PlanHash: plan.Hash, AllowProxied: *proxied})
	if err != nil {
		return fail(err)
	}
	return watch(m)
}

// watchMove reads this move's own record until its job stops.
func watchMove(ctx context.Context, c *Client, m domainmove.Move, poll, timeout time.Duration) (domainmove.Move, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	guard := newPollGuard()
	stillRunning := func() error { return fmt.Errorf("still %s after %s", m.Status, timeout) }
	for m.Status == domainmove.StatusRunning || m.Status == domainmove.StatusUndoing {
		select {
		case <-ctx.Done():
			return m, stillRunning()
		case <-time.After(poll):
		}
		next, err := c.GetDomainMove(ctx, m.ID)
		if err != nil {
			if ctx.Err() != nil {
				return m, stillRunning()
			}
			if err = guard.failed(err); err != nil {
				return m, err
			}
			continue
		}
		guard.ok()
		m = next
	}
	return m, nil
}

func moveList(in []string) string { return strings.Join(sanitizeAll(in), ", ") }

func printMovePlan(out io.Writer, p domainmove.Plan) {
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(out, format+"\n", args...) }
	line("Move %s to %s", p.From, p.To)
	for _, h := range p.Hosts {
		line("  %s: %s -> %s", sanitizeServerText(h.App), sanitizeServerText(h.Old), sanitizeServerText(h.New))
		if len(h.Blockers) > 0 {
			line("    left out: %s", moveList(h.Blockers))
			continue
		}
		if h.DNS != domainmove.DNSReady {
			line("    DNS %s, the record is created by: %s %s", h.DNS, h.RecordBy, moveList(h.Addresses))
		}
		if len(h.Copies) > 0 {
			line("    settings copied: %s", moveList(h.Copies))
		}
		if len(h.NotCopied) > 0 {
			line("    settings not copied: %s", moveList(h.NotCopied))
		}
	}
	for _, a := range p.Apps {
		if len(a.Blockers) > 0 {
			line("  app %s is left as it is: %s", sanitizeServerText(a.App), moveList(a.Blockers))
			continue
		}
		if len(a.Variables) > 0 {
			line("  app %s: change %s and restart", sanitizeServerText(a.App), moveList(a.Variables))
		}
		if len(a.Emails) > 0 {
			line("  app %s: email addresses left as they are in %s", sanitizeServerText(a.App), moveList(a.Emails))
		}
		if len(a.Unchecked) > 0 {
			line("  app %s: secrets not checked: %s", sanitizeServerText(a.App), moveList(a.Unchecked))
		}
	}
	if p.Hidden > 0 {
		line("  %d app(s) you cannot see also use %s and are not moved", p.Hidden, p.From)
	}
	if len(p.MailDomains) > 0 {
		line("  mail domains not changed: %s", moveList(p.MailDomains))
	}
	line("  change yourself: callback addresses at login providers, webhooks at other services and files that name %s", p.From)
}

func printDomainMoveUndoPlan(out io.Writer, m domainmove.Move) {
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(out, format+"\n", args...) }
	line("Undo %s to %s", m.From, m.To)
	for _, h := range m.Hosts {
		if h.Redirected {
			line("  stop redirecting %s to %s", sanitizeServerText(h.Old), sanitizeServerText(h.New))
		}
		if h.Added {
			line("  remove %s from %s", sanitizeServerText(h.New), sanitizeServerText(h.App))
		}
	}
	for _, a := range m.Apps {
		if len(a.Variables) > 0 && (a.State == domainmove.StateDone || a.State == domainmove.StateFailed || a.State == domainmove.StateSaved) {
			line("  app %s: put back %s where they still hold the value the move wrote, and restart", sanitizeServerText(a.App), moveList(a.Variables))
		}
	}
	line("  DNS records stay as they are")
}

func printMove(out io.Writer, m domainmove.Move) {
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(out, format+"\n", args...) }
	line("%s  %s -> %s  %s %s", m.ID, m.From, m.To, m.Status, m.Reason)
	for _, h := range m.Hosts {
		line("  %s -> %s  %s %s %s", sanitizeServerText(h.Old), sanitizeServerText(h.New), h.State, h.Reason, sanitizeServerText(h.Detail))
	}
	for _, a := range m.Apps {
		if a.State != domainmove.StateUnchanged {
			line("  app %s  %s %s %s", sanitizeServerText(a.App), a.State, a.Reason, sanitizeServerText(a.Detail))
		}
	}
	if m.Hidden > 0 {
		line("  %d app(s) you cannot see are not listed", m.Hidden)
	}
	if m.Undoing && (m.Status == domainmove.StatusInterrupted || m.Status == domainmove.StatusAttention) {
		line("  Continue undo: domains move-all resume %s", m.ID)
	}
}

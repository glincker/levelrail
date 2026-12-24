package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/standalone"
)

const (
	fixAllPlanned      = "planned"
	fixAllWritten      = "written"
	fixAllAlreadyRight = "already_right"
	fixAllLeftAlone    = "left_alone"
	fixAllLeftOut      = "left_out"
	fixAllCannotFix    = "cannot_fix"
	fixAllNotChecked   = "not_checked"
	fixAllChanged      = "changed"
	fixAllNeedsCode    = "needs_code"
	fixAllFailed       = "failed"
	fixAllUnclear      = "unclear"
	fixAllNotRun       = "not_run"
)

// Provider failures arrive as text inside a 200; these would repeat for every later domain.
var fixAllRepeats = regexp.MustCompile(`(?i)could not reach the dns provider|could not read the zone|\b(401|403|429)\b|unauthorized|forbidden|rate.?limit`)

type fixAllRow struct {
	App      string   `json:"app"`
	Domain   string   `json:"domain"`
	Status   string   `json:"status"`
	Check    string   `json:"check,omitempty"`
	Method   string   `json:"method,omitempty"`
	Provider string   `json:"provider,omitempty"`
	Proxied  bool     `json:"proxied,omitempty"`
	Now      []string `json:"now,omitempty"`
	New      []string `json:"new,omitempty"`
	Message  string   `json:"message,omitempty"`
	Command  string   `json:"command,omitempty"`

	plan  fixDNSResult
	needs []string
}

type fixAllReport struct {
	DryRun  bool         `json:"dry_run"`
	Domains []*fixAllRow `json:"domains"`
	Written int          `json:"written"`
	Open    int          `json:"not_fixed"`
	Stopped string       `json:"stopped,omitempty"`
}

type fixAllRun struct {
	prog, app         string
	dry, replace, yes bool
	jsonOut           bool
	of                outputFlags
	client            *Client
	stdout, stderr    io.Writer
}

func (f *fixAllRun) structured() bool {
	// ref: bb6192052d6b
	return f.jsonOut || f.of.Query != "" || (f.of.Format != outputTable && f.of.Format != outputWide)
}

func apiStatus(err error) int {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode
	}
	return 0
}

// refusedForAll is an answer every later call would get too.
func refusedForAll(err error) bool {
	s := apiStatus(err)
	return s == http.StatusUnauthorized || s == http.StatusForbidden || s == http.StatusTooManyRequests
}

func fixAllScope(d apiclient.DomainResource) string {
	if d.Kind == "standalone" {
		return standalone.Scope
	}
	return d.ServiceName
}

// targets lists the attached domains the caller can see, without generated names or bare zones.
func (f *fixAllRun) targets(ctx context.Context) ([]*fixAllRow, error) {
	domains, err := f.client.ListDomains(ctx)
	if err != nil {
		return nil, fmt.Errorf("list domains: %w", err)
	}
	var out []*fixAllRow
	for _, d := range domains {
		if d.Automatic || d.Kind == "cloudflare" || (f.app != "" && d.ServiceName != f.app) {
			continue
		}
		out = append(out, &fixAllRow{App: fixAllScope(d), Domain: strings.ToLower(d.Domain)})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Domain < out[b].Domain })
	return out, nil
}

// inspect keeps the broken and the unreadable domains and plans each broken one. No writes.
func (f *fixAllRun) inspect(ctx context.Context, all []*fixAllRow) ([]*fixAllRow, error) {
	var rows []*fixAllRow
	for _, r := range all {
		check, err := f.client.CheckDomain(ctx, r.App, r.Domain)
		switch {
		case refusedForAll(err):
			return nil, fmt.Errorf("check %q: %w", r.Domain, err)
		case apiStatus(err) == http.StatusNotFound:
			r.Status, r.Message = fixAllLeftOut, "this domain cannot be checked here: "+sanitizeServerText(err.Error())
		case err != nil:
			r.Status, r.Message = fixAllNotChecked, sanitizeServerText(err.Error())
		case check.Verdict == "unknown":
			r.Status, r.Message = fixAllNotChecked, "the DNS answers could not be judged"
		case check.Status == "unconfigured":
			r.Status, r.Message = fixAllNotChecked, "the server does not know its own public address"
		case check.Status != "not_resolving" && check.Status != "resolves_elsewhere":
			continue
		default:
			r.Check = sanitizeServerText(check.Status)
			reach, err := f.client.GetDomainReach(ctx, r.Domain)
			switch {
			case refusedForAll(err):
				return nil, fmt.Errorf("read how visitors reach %q: %w", r.Domain, err)
			case err != nil:
				r.Status, r.Message = fixAllNotChecked, "could not read how visitors reach it: "+sanitizeServerText(err.Error())
			case reach.Mode == "tailnet":
				r.Status, r.Message = fixAllLeftOut, "tailnet name, a bulk run never changes it"
			default:
				if err := f.plan(ctx, r, check); err != nil {
					return nil, err
				}
			}
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func (f *fixAllRun) plan(ctx context.Context, r *fixAllRow, check apiclient.DomainCheckResource) error {
	res, needs, err := planFixDNS(ctx, f.client, r.App, r.Domain, true)
	var apiErr *apiError
	switch {
	case refusedForAll(err):
		return fmt.Errorf("plan %q: %w", r.Domain, err)
	case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound:
		r.Status, r.Message = fixAllLeftOut, sanitizeServerText(err.Error())
		return nil
	// A wrapped error came from the request itself; a bare one is the server's reason it cannot fix.
	case err != nil && (errors.Unwrap(err) != nil || fixAllRepeats.MatchString(err.Error())):
		r.Status, r.Message = fixAllNotChecked, sanitizeServerText(err.Error())
		return nil
	case err != nil:
		r.Status, r.Message = fixAllCannotFix, sanitizeServerText(err.Error())
		return nil
	}
	r.plan, r.needs = res, needs
	r.Method, r.Provider, r.Proxied = res.Method, sanitizeServerText(res.Provider), res.Proxied
	r.New = fixAllSanitized(res.Create)
	if len(check.ResolvedHosts) > 0 {
		r.Now = []string{"resolves to " + sanitizeServerText(strings.Join(check.ResolvedHosts, ", "))}
	} else {
		r.Now = []string{"does not resolve"}
	}
	r.Now = append(r.Now, fixAllSanitized(res.Replaces)...)

	single := fmt.Sprintf("%s domains fix-dns %s %s", f.prog, sanitizeServerText(r.App), sanitizeServerText(r.Domain))
	// A tunnel name with right DNS resolves to the provider, so only a new record can explain "elsewhere".
	changesDNS := res.Method == fixMethodRecord || slices.ContainsFunc(res.Create, func(s string) bool { return strings.HasPrefix(s, "CNAME ") })
	switch {
	case takesPrivatePublic(check.ResolvedHosts, res.Create):
		r.Status, r.Message = fixAllLeftOut, "it resolves to a private or tailnet address, which a bulk run never replaces with a public one"
	case slices.Contains(needs, "connector"):
		r.Status, r.Command = fixAllLeftAlone, single+" --replace --replace-connector"
		r.Message = "this would switch the server's tunnel connector, which a bulk run never does"
	case (len(res.Replaces) > 0 || len(needs) > 0) && !f.replace:
		r.Status, r.Command = fixAllLeftAlone, single+" --replace"
		r.Message = "something else is set up for this name; pass --replace to overwrite it"
	case len(res.Create) == 0:
		r.Status, r.Message = fixAllAlreadyRight, "the record already points here; it may still be propagating or behind a proxy"
	case check.Status == "resolves_elsewhere" && changesDNS && len(res.Replaces) == 0 && !f.replace:
		r.Status, r.Command = fixAllLeftAlone, single
		r.Message = "it resolves elsewhere and no record here explains why (wildcard, private or split DNS); pass --replace to write anyway"
	case res.planHash == "":
		r.Status, r.Message = fixAllCannotFix, "the server gave no plan hash, so a change could not be detected; upgrade the server"
	default:
		r.Status = fixAllPlanned
	}
	return nil
}

// Shared address space used by tailnets, which netip does not count as private.
var fixAllSharedSpace = netip.MustParsePrefix("100.64.0.0/10")

func insideOnly(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && (ip.IsPrivate() || fixAllSharedSpace.Contains(ip.Unmap()))
}

// takesPrivatePublic is true when a planned write would move a private name to a public value.
func takesPrivatePublic(resolved, create []string) bool {
	return slices.ContainsFunc(resolved, insideOnly) && slices.ContainsFunc(create, func(line string) bool {
		_, value, ok := strings.Cut(line, " -> ")
		return ok && !insideOnly(value)
	})
}

func fixAllSanitized(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, sanitizeServerText(s))
	}
	return out
}

func samePlan(shown *fixAllRow, fresh fixDNSResult, needs []string) bool {
	return fresh.Method == shown.plan.Method && fresh.Provider == shown.plan.Provider && fresh.Proxied == shown.plan.Proxied &&
		slices.Equal(fresh.Create, shown.plan.Create) && slices.Equal(fresh.Replaces, shown.plan.Replaces) &&
		slices.Equal(needs, shown.needs)
}

type fixAllWait struct {
	row *fixAllRow
	run goLiveResult
	err error
}

// write fixes one domain. It returns the run to wait for, and why the whole run must stop or "".
func (f *fixAllRun) write(ctx context.Context, r *fixAllRow) (*fixAllWait, string) {
	// Go-live would attach a domain that was removed meanwhile, so look again first.
	current, err := f.targets(ctx)
	if err != nil {
		r.Status, r.Message = fixAllNotRun, sanitizeServerText(err.Error())
		return nil, r.Message
	}
	if !slices.ContainsFunc(current, func(c *fixAllRow) bool { return c.App == r.App && c.Domain == r.Domain }) {
		r.Status, r.Message = fixAllChanged, "the domain is no longer attached; nothing was written"
		return nil, ""
	}
	fresh, needs, err := planFixDNS(ctx, f.client, r.App, r.Domain, true)
	if err != nil {
		r.Status, r.Message = fixAllNotRun, "could not plan it again, nothing was written: "+sanitizeServerText(err.Error())
		s := apiStatus(err)
		noAnswer := errors.Unwrap(err) != nil && (s == 0 || s >= http.StatusInternalServerError)
		if refusedForAll(err) || noAnswer || fixAllRepeats.MatchString(err.Error()) {
			return nil, r.Message
		}
		return nil, ""
	}
	if !samePlan(r, fresh, needs) {
		r.Status, r.Message = fixAllChanged, "the plan changed since it was shown; nothing was written"
		return nil, ""
	}
	if r.plan.Method == fixMethodTunnel {
		pub, err := f.client.PublishApp(ctx, apiclient.PublishAppRequest{AppID: r.App, Hostname: r.Domain, Overwrite: len(r.needs) > 0, PlanHash: r.plan.planHash})
		if err != nil {
			return nil, f.writeError(ctx, r, err)
		}
		r.Status, r.Message = fixAllWritten, "published, check: "+orDash(sanitizeServerText(pub.CheckResult))
		return nil, ""
	}
	// Replace only when a record to replace was shown.
	run, err := f.client.RunGoLive(ctx, r.App, r.Domain, apiclient.GoLiveRequest{DNS: "auto", Replace: len(r.plan.Replaces) > 0, Automation: fixDNSAutomation(), PlanHash: r.plan.planHash})
	if err != nil {
		return nil, f.writeError(ctx, r, err)
	}
	if len(run.DNS) == 0 || !slices.Contains([]string{"created", "updated", dnsUnchanged}, run.DNS[0].DNS) {
		r.Status, r.Message = fixAllFailed, "no record was written"
		if len(run.DNS) == 0 {
			return nil, ""
		}
		if run.DNS[0].Message != "" {
			r.Message = sanitizeServerText(run.DNS[0].Message)
		}
		if run.DNS[0].DNS == dnsConflict {
			r.Status = fixAllChanged
		}
		// An error can mean the old record is already deleted, so no other domain is touched.
		if run.DNS[0].DNS == "error" {
			if run.RunID != "" {
				r.Command = fmt.Sprintf("%s domains go-live undo %s", f.prog, sanitizeServerText(run.RunID))
			}
			return nil, r.Message
		}
		if fixAllRepeats.MatchString(r.Message) {
			return nil, r.Message
		}
		return nil, ""
	}
	r.Status = fixAllWritten
	return &fixAllWait{row: r, run: run}, ""
}

// wait polls all written domains together, under one deadline.
func (f *fixAllRun) wait(ctx context.Context, pending []*fixAllWait, opts waitOptions) {
	deadline := time.Now().Add(opts.timeout)
	for len(pending) > 0 {
		var still []*fixAllWait
		for _, p := range pending {
			if p.run.State != goLiveStateLive && p.run.State != goLiveStateFailed {
				next, err := f.client.GetGoLive(ctx, p.run.App, p.run.Domain)
				if refusedForAll(err) {
					for _, q := range pending {
						if q.row.Message == "" {
							q.row.Message = "written, but its state could not be read: " + sanitizeServerText(err.Error())
						}
					}
					return
				}
				if p.err = err; err == nil {
					p.run = next
				}
			}
			switch p.run.State {
			case goLiveStateLive:
				p.row.Message = "live"
			case goLiveStateFailed:
				p.row.Message = f.notLive(p)
			default:
				still = append(still, p)
			}
		}
		pending = still
		if len(pending) > 0 && !time.Now().Before(deadline) {
			for _, p := range pending {
				p.row.Message = f.notLive(p)
			}
			return
		}
		if len(pending) > 0 {
			goLiveSleep(opts.poll)
		}
	}
}

func (f *fixAllRun) notLive(p *fixAllWait) string {
	if p.err != nil {
		return "written, but its state could not be read: " + sanitizeServerText(p.err.Error())
	}
	blocker, _ := goLiveBlocker(p.run, f.prog)
	return "written, not live yet: " + sanitizeServerText(blocker)
}

// writeError sorts a failed write: refused, or no clear answer and therefore read again, never resent.
func (f *fixAllRun) writeError(ctx context.Context, r *fixAllRow, err error) string {
	msg := sanitizeServerText(err.Error())
	r.Status, r.Message = fixAllFailed, msg
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		switch {
		case strings.HasPrefix(apiErr.Code, "step_up"):
			r.Status, r.Message = fixAllNeedsCode, "this change needs a one-time code; codes are not reused across domains"
			r.Command = fmt.Sprintf("%s domains fix-dns %s %s --otp <code>", f.prog, sanitizeServerText(r.App), sanitizeServerText(r.Domain))
			if len(r.needs) > 0 {
				r.Command += " --replace"
			}
			return ""
		case refusedForAll(err):
			return msg
		case apiErr.StatusCode == http.StatusConflict:
			r.Status, r.Message = fixAllChanged, "changed since the plan, nothing was written: "+msg
			return ""
		case apiErr.StatusCode < http.StatusInternalServerError:
			return ""
		}
	}
	again, needs, rerr := planFixDNS(ctx, f.client, r.App, r.Domain, true)
	if rerr == nil && len(again.Create) == 0 && len(again.Replaces) == 0 && len(needs) == 0 {
		r.Status, r.Message = fixAllWritten, "the write gave no clear answer, but reading again shows it is in place"
		return ""
	}
	r.Status, r.Message = fixAllUnclear, "no clear answer, check the record before running again: "+msg
	if rerr != nil || apiStatus(err) != http.StatusInternalServerError {
		return msg
	}
	return ""
}

func printFixAllPlan(w io.Writer, rows []*fixAllRow) {
	for _, r := range rows {
		_, _ = fmt.Fprintf(w, "%s (%s)", sanitizeServerText(r.Domain), sanitizeServerText(r.App))
		if r.Provider != "" {
			_, _ = fmt.Fprintf(w, "  provider %s", r.Provider)
		}
		if r.Proxied {
			_, _ = fmt.Fprint(w, ", proxied")
		}
		_, _ = fmt.Fprintln(w)
		for _, s := range r.Now {
			_, _ = fmt.Fprintf(w, "  now: %s\n", s)
		}
		for _, s := range r.New {
			_, _ = fmt.Fprintf(w, "  new: %s\n", s)
		}
		if r.Status != fixAllPlanned {
			printFixAllOutcome(w, r)
		} else if len(r.needs) > 0 {
			_, _ = fmt.Fprintf(w, "  overwrites: %s\n", sanitizeServerText(strings.Join(r.needs, ", ")))
		}
	}
}

func printFixAllOutcome(w io.Writer, r *fixAllRow) {
	_, _ = fmt.Fprintf(w, "  %s: %s\n", strings.ReplaceAll(r.Status, "_", " "), r.Message)
	if r.Command != "" {
		_, _ = fmt.Fprintf(w, "  run: %s\n", r.Command)
	}
}

func runFixDNSAll(f *fixAllRun) int {
	ctx := context.Background()
	all, err := f.targets(ctx)
	if err != nil {
		return reportError(f.stdout, f.stderr, f.jsonOut, err)
	}
	rows, err := f.inspect(ctx, all)
	if err != nil {
		return reportError(f.stdout, f.stderr, f.jsonOut, err)
	}
	var queue []*fixAllRow
	for _, r := range rows {
		if r.Status == fixAllPlanned {
			queue = append(queue, r)
		}
	}
	rep := fixAllReport{DryRun: f.dry, Domains: append([]*fixAllRow{}, rows...)}
	// The plan goes to stderr when stdout carries the result document.
	planOut := f.stdout
	if f.structured() {
		planOut = f.stderr
	}
	if !f.structured() || (!f.dry && !f.yes) {
		if len(rows) == 0 {
			_, _ = fmt.Fprintf(planOut, "no broken domains among the %d domains you can see\n", len(all))
		} else {
			_, _ = fmt.Fprintf(planOut, "broken or unchecked, of the %d domains you can see: %d\n", len(all), len(rows))
			printFixAllPlan(planOut, rows)
		}
	}
	if !f.dry && len(queue) > 0 {
		if err := confirmAction(os.Stdin, f.stderr, fmt.Sprintf("write DNS for %d domain(s)", len(queue)), f.yes, "--yes"); err != nil {
			return reportError(f.stdout, f.stderr, f.jsonOut, err)
		}
		var pending []*fixAllWait
		for _, r := range queue {
			if rep.Stopped != "" {
				r.Status, r.Message = fixAllNotRun, "the run stopped before this domain"
			} else {
				var w *fixAllWait
				if w, rep.Stopped = f.write(ctx, r); w != nil {
					pending = append(pending, w)
				}
			}
		}
		if len(pending) > 0 {
			f.wait(ctx, pending, resolveWaitOptions(ctx, f.client, f.prog, 0, 0))
		}
		if !f.structured() {
			for _, r := range queue {
				_, _ = fmt.Fprintln(f.stdout, sanitizeServerText(r.Domain))
				printFixAllOutcome(f.stdout, r)
			}
		}
	}
	for _, r := range rows {
		switch r.Status {
		case fixAllWritten:
			rep.Written++
		case fixAllAlreadyRight:
		default:
			rep.Open++
		}
	}
	code := writeScheduledTaskResult(f.stdout, f.stderr, f.of, rep, func() {
		if rep.Stopped != "" {
			_, _ = fmt.Fprintf(f.stdout, "stopped: %s\n", rep.Stopped)
		}
		if f.dry {
			_, _ = fmt.Fprintf(f.stdout, "dry run, nothing written. %d would be written.\n", len(queue))
		} else if len(rows) > 0 {
			_, _ = fmt.Fprintf(f.stdout, "written %d, not fixed %d\n", rep.Written, rep.Open)
		}
	})
	if code == exitOK && !f.dry && rep.Open > 0 {
		return exitAPIError
	}
	return code
}

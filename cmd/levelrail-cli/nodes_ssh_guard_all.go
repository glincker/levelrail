package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// sshGuardLocalID is the control plane host's id when it has no node row.
const sshGuardLocalID = "local"

// Shortest prefixes --allow takes; anything wider is almost certainly a typo.
const (
	minAllowBits4 = 8
	minAllowBits6 = 16
)

// Per server states of an --every-node run.
const (
	guardOn            = "on"
	guardOff           = "off"
	guardWouldTurnOn   = "would_turn_on"
	guardTurnedOn      = "turned_on"
	guardUnsupported   = "unsupported"
	guardNotProtecting = "on_not_protecting"
	guardNotChecked    = "not_checked"
	guardNotAttempted  = "not_attempted"
	guardFailed        = "failed"
	guardUnclear       = "unclear"
)

// The server's wording for a node it could not ask.
const sshGuardUnreachable = "the node could not be reached"

type sshGuardServer struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	State     string   `json:"state"`
	Reason    string   `json:"reason,omitempty"`
	Allowlist []string `json:"allowlist,omitempty"`
	AddAllow  []string `json:"add_allow,omitempty"`
	Blocks    int      `json:"blocks"`
}

type sshGuardEveryReport struct {
	Command string           `json:"command"`
	DryRun  bool             `json:"dry_run,omitempty"`
	Scope   string           `json:"scope"`
	Allow   []string         `json:"allow,omitempty"`
	Servers []sshGuardServer `json:"servers"`
	Done    []string         `json:"done"`
	NotDone []string         `json:"not_done"`
	Stopped string           `json:"stopped,omitempty"`
	TurnOff string           `json:"turn_off,omitempty"`
}

func wantsEveryNode(args []string) bool {
	// ref: 51baad307d8a
	return slices.ContainsFunc(args, func(a string) bool {
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		return strings.HasPrefix(a, "-") && name == "every-node"
	})
}

// parseGuardAllow normalizes as the server stores it and refuses a range that would exempt much of the internet.
func parseGuardAllow(s string) (string, error) {
	s = strings.TrimSpace(s)
	var p netip.Prefix
	if a, err := netip.ParseAddr(s); err == nil {
		a = a.Unmap().WithZone("")
		p = netip.PrefixFrom(a, a.BitLen())
	} else {
		parsed, err := netip.ParsePrefix(s)
		if err != nil {
			return "", newValidationError("--allow %q must be an IP address or CIDR", s)
		}
		// An IPv4-mapped range never matches as written, so store it as IPv4.
		if parsed.Addr().Is4In6() {
			if parsed.Bits() < 96 {
				return "", newValidationError("--allow %q is an IPv4-mapped range shorter than /96: write it as an IPv4 CIDR", s)
			}
			parsed = netip.PrefixFrom(parsed.Addr().Unmap(), parsed.Bits()-96)
		}
		p = parsed.Masked()
	}
	shortest := minAllowBits6
	if p.Addr().Is4() {
		shortest = minAllowBits4
	}
	if p.Bits() < shortest {
		return "", newValidationError("--allow %q is too wide (shortest allowed is /%d): the guard would never block most of the internet", s, shortest)
	}
	return p.String(), nil
}

// runNodesSSHGuardEvery implements "nodes ssh-guard --every-node status|on".
func runNodesSSHGuardEvery(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, urlP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "nodes ssh-guard --every-node", "print one JSON document to stdout and nothing else", stderr)
	every := fs.Bool("every-node", false, "every server you can see")
	dryRun := fs.Bool("dry-run", false, "on: show what would change and change nothing")
	yes := fs.Bool("yes", false, "on: do not ask for confirmation")
	var allow []string
	var allowErr error
	fs.Func("allow", "on: address or CIDR to add to each server's allowlist first (repeatable)", func(v string) error {
		cidr, err := parseGuardAllow(v)
		if err != nil {
			allowErr = err
			return nil
		}
		allow = append(allow, cidr)
		return nil
	})
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "ssh-guard --every-node status | on [--allow CIDR] [--dry-run] [--yes]",
			"Shows or turns on the SSH guard on every server you can see, one at a time.\nThere is no bulk off: turn it off per server with nodes ssh-guard <node> off."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, urlP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if allowErr != nil {
		return reportError(stdout, stderr, jsonOut, allowErr)
	}
	pos := fs.Args()
	if !*every || len(pos) != 1 || (pos[0] != "status" && pos[0] != "on") {
		return reportError(stdout, stderr, jsonOut, newValidationError("use --every-node with status or on, and no server name"))
	}
	verb := pos[0]
	if verb == "status" && (len(allow) > 0 || *dryRun || *yes) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--allow, --dry-run and --yes only apply to on"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	report, thresholds, failed, err := surveySSHGuard(ctx, client)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	report.Command, report.DryRun, report.Allow = verb, *dryRun, allow

	render := func(code int) int {
		if err := renderResult(stdout, of.Format, of.Query, report, func() { printSSHGuardEvery(stdout, report) }); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return code
	}
	surveyCode := exitOK
	if failed {
		surveyCode = exitAPIError
	}
	if verb == "status" {
		return render(surveyCode)
	}

	planned := planSSHGuard(&report, allow)
	report.TurnOff = prog + " nodes ssh-guard <server id> off"
	if planned > 0 || *dryRun {
		printSSHGuardPlan(stderr, prog, report, thresholds)
	}
	if *dryRun {
		report.finish()
		return render(surveyCode)
	}
	if planned == 0 {
		report.finish()
		return render(sshGuardOnCode(report, surveyCode))
	}
	question := fmt.Sprintf("Turn on the SSH guard on %d server(s)", planned)
	if err := confirmAction(stdinSource, stderr, question, *yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	stopErr := applySSHGuard(ctx, client, &report, allow)
	report.finish()
	switch {
	case stopErr != nil:
		_, _ = fmt.Fprintf(stderr, "stopped: %s\n", report.Stopped)
		return render(exitCodeForError(stopErr))
	case slices.ContainsFunc(report.Servers, func(s sshGuardServer) bool { return s.State == guardFailed }):
		return render(exitAPIError)
	}
	return render(sshGuardOnCode(report, surveyCode))
}

// sshGuardOnCode fails a real run that leaves a server unprotected for a reason that can be fixed.
func sshGuardOnCode(r sshGuardEveryReport, surveyCode int) int {
	open := func(s sshGuardServer) bool { return s.State == guardNotChecked || s.State == guardNotProtecting }
	if surveyCode == exitOK && slices.ContainsFunc(r.Servers, open) {
		return exitCheckFailed
	}
	return surveyCode
}

// surveySSHGuard reads every server without changing anything. failed reports a read the API refused.
func surveySSHGuard(ctx context.Context, client *Client) (sshGuardEveryReport, *apiclient.SSHGuard, bool, error) {
	report := sshGuardEveryReport{Scope: "servers you can see", Servers: []sshGuardServer{}, Done: []string{}, NotDone: []string{}}
	nodes, err := client.ListNodes(ctx)
	if err != nil {
		return report, nil, false, fmt.Errorf("list nodes: %w", err)
	}
	if !slices.ContainsFunc(nodes, func(n apiclient.NodeResource) bool { return n.IsLocal }) {
		nodes = append([]apiclient.NodeResource{{ID: sshGuardLocalID, Name: "control plane host", IsLocal: true}}, nodes...)
	}
	var thresholds *apiclient.SSHGuard
	failed := false
	for _, n := range nodes {
		s := sshGuardServer{ID: n.ID, Name: sanitizeServerText(n.Name)}
		if !n.IsLocal && (n.Status == "offline" || n.Status == "pending") {
			s.State, s.Reason = guardNotChecked, "the server is "+sanitizeServerText(n.Status)
			report.Servers = append(report.Servers, s)
			continue
		}
		g, err := client.GetSSHGuard(ctx, n.ID)
		if err != nil {
			var apiErr *apiError
			if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusTooManyRequests) {
				return report, nil, false, fmt.Errorf("read ssh guard: %w", err)
			}
			failed = true
			s.State, s.Reason = guardNotChecked, sanitizeServerText(err.Error())
		} else {
			s.read(g)
			if thresholds == nil {
				thresholds = &g
			}
		}
		report.Servers = append(report.Servers, s)
	}
	return report, thresholds, failed, nil
}

func (s *sshGuardServer) read(g apiclient.SSHGuard) {
	s.Reason = sanitizeServerText(g.Reason)
	s.Blocks = len(g.Blocks)
	s.Allowlist = nil
	for _, a := range g.Allowlist {
		s.Allowlist = append(s.Allowlist, sanitizeServerText(a))
	}
	switch {
	case g.Enabled && g.Supported:
		s.State = guardOn
	case g.Enabled:
		s.State = guardNotProtecting
	case g.Supported:
		s.State = guardOff
	case g.Reason == sshGuardUnreachable:
		s.State = guardNotChecked
	default:
		s.State = guardUnsupported
	}
}

func missingAllow(have, want []string) []string {
	var out []string
	for _, c := range want {
		if !slices.Contains(have, c) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func planSSHGuard(report *sshGuardEveryReport, allow []string) int {
	planned := 0
	for i := range report.Servers {
		s := &report.Servers[i]
		if s.State == guardOff {
			s.State, s.AddAllow = guardWouldTurnOn, missingAllow(s.Allowlist, allow)
			planned++
		} else if len(allow) > 0 && (s.State == guardOn || s.State == guardNotProtecting) && len(missingAllow(s.Allowlist, allow)) > 0 {
			s.Reason = strings.TrimSpace(s.Reason + " (settings left as they are, --allow not added here)")
		}
	}
	return planned
}

// errGuardStop marks a stop that no API call reported.
var errGuardStop = &apiError{StatusCode: http.StatusConflict, Message: "stopped"}

// applySSHGuard changes one server at a time. A returned error means the run stopped.
func applySSHGuard(ctx context.Context, client *Client, report *sshGuardEveryReport, allow []string) error {
	for i := range report.Servers {
		s := &report.Servers[i]
		if s.State != guardWouldTurnOn {
			continue
		}
		stop, err := turnOnSSHGuard(ctx, client, s, allow)
		if !stop {
			continue
		}
		if err == nil {
			err = errGuardStop
		}
		report.Stopped = fmt.Sprintf("at %s: %s", s.Name, s.Reason)
		for j := i + 1; j < len(report.Servers); j++ {
			if report.Servers[j].State == guardWouldTurnOn {
				report.Servers[j].State = guardNotAttempted
			}
		}
		return err
	}
	return nil
}

func turnOnSSHGuard(ctx context.Context, client *Client, s *sshGuardServer, allow []string) (bool, error) {
	// Read again: the plan may be older than a step the operator took elsewhere.
	now, err := client.GetSSHGuard(ctx, s.ID)
	if err != nil {
		s.State, s.Reason = guardFailed, "could not read the state, nothing changed: "+sanitizeServerText(err.Error())
		var apiErr *apiError
		return !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound, err
	}
	s.read(now)
	if s.State != guardOff {
		s.AddAllow = nil
		return false, nil
	}
	for _, cidr := range missingAllow(now.Allowlist, allow) {
		stored := func(g apiclient.SSHGuard) bool { return slices.Contains(g.Allowlist, cidr) }
		_, stop, err := changeSSHGuard(ctx, client, s, "allow "+cidr, stored, func() (apiclient.SSHGuard, error) {
			return client.AllowSSHGuard(ctx, s.ID, cidr, true)
		})
		if s.State == guardFailed || s.State == guardUnclear {
			return stop, err
		}
		s.Allowlist = append(s.Allowlist, cidr)
	}
	enabled := func(g apiclient.SSHGuard) bool { return g.Enabled }
	res, stop, err := changeSSHGuard(ctx, client, s, "turn on", enabled, func() (apiclient.SSHGuard, error) {
		return client.SetSSHGuard(ctx, s.ID, true)
	})
	if s.State == guardFailed || s.State == guardUnclear {
		return stop, err
	}
	s.read(res)
	if !res.Enabled || !res.Supported {
		s.State = guardUnclear
		s.Reason = "switched on, but the server stopped answering: check it before you go on. " + s.Reason
		return true, nil
	}
	s.State = guardTurnedOn
	if blockedAllowed(res.Blocks, allow) {
		s.Reason = "an address you allowed is blocked: check it, or turn the guard off here"
		return true, nil
	}
	return false, nil
}

// changeSSHGuard runs one write. No answer or a 5xx is read back, never repeated.
func changeSSHGuard(ctx context.Context, client *Client, s *sshGuardServer, what string, applied func(apiclient.SSHGuard) bool,
	write func() (apiclient.SSHGuard, error)) (apiclient.SSHGuard, bool, error) {
	res, err := write()
	if err == nil {
		if applied(res) {
			return res, false, nil
		}
		s.State, s.Reason = guardFailed, what+": the server answered but did not apply it"
		return res, true, nil
	}
	msg := what + ": " + sanitizeServerText(err.Error())
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode < http.StatusInternalServerError {
		s.State, s.Reason = guardFailed, msg
		switch apiErr.StatusCode {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
			return res, true, err
		}
		return res, false, err
	}
	read, rerr := client.GetSSHGuard(ctx, s.ID)
	if rerr == nil && applied(read) {
		return read, false, nil
	}
	s.State, s.Reason = guardUnclear, msg+" (read again, not confirmed)"
	return res, true, err
}

func blockedAllowed(blocks []apiclient.SSHGuardBlock, allow []string) bool {
	for _, b := range blocks {
		ip, err := netip.ParseAddr(b.IP)
		if err != nil {
			continue
		}
		for _, c := range allow {
			if p, err := netip.ParsePrefix(c); err == nil && p.Contains(ip) {
				return true
			}
		}
	}
	return false
}

// finish names what was done and what was not; already guarded servers are neither.
func (r *sshGuardEveryReport) finish() {
	for _, s := range r.Servers {
		switch s.State {
		case guardTurnedOn:
			r.Done = append(r.Done, s.Name)
		case guardOn:
		default:
			r.NotDone = append(r.NotDone, s.Name)
		}
	}
}

func printSSHGuardPlan(out io.Writer, prog string, r sshGuardEveryReport, g *apiclient.SSHGuard) {
	_, _ = fmt.Fprintf(out, "Plan for %s:\n", r.Scope)
	writeSSHGuardTable(out, r.Servers)
	if g != nil {
		_, _ = fmt.Fprintf(out, "Blocks after %d failures in %ds for %ds, at most %d.\n", g.MaxFailures, g.WindowSeconds, g.BlockSeconds, g.MaxBlocks)
	}
	_, _ = fmt.Fprintln(out, "Never blocked: loopback, private, link-local and carrier NAT ranges, control plane and node addresses, each allowlist,")
	_, _ = fmt.Fprintln(out, "successful logins of the last 24 hours, and the address the server sees you calling from (kept 24 hours, lost on restart).")
	if len(r.Allow) == 0 {
		_, _ = fmt.Fprintln(out, "No --allow given: if you reach SSH through a NAT or another address than this API, add it with --allow.")
	}
	_, _ = fmt.Fprintf(out, "To turn it off again: %s nodes ssh-guard <server id> off\n", prog)
}

func writeSSHGuardTable(out io.Writer, servers []sshGuardServer) {
	w := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "SERVER\tID\tSTATE\tBLOCKS\tALLOWLIST\tNOTE")
	for _, s := range servers {
		list := strings.Join(s.Allowlist, ",")
		if len(s.AddAllow) > 0 && s.State == guardWouldTurnOn {
			list = strings.TrimSpace(list + " add:" + strings.Join(s.AddAllow, ","))
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n", s.Name, sanitizeServerText(s.ID), s.State, s.Blocks, list, s.Reason)
	}
	_ = w.Flush()
}

func printSSHGuardEvery(out io.Writer, r sshGuardEveryReport) {
	writeSSHGuardTable(out, r.Servers)
	if r.Command != "on" {
		return
	}
	if r.DryRun {
		_, _ = fmt.Fprintln(out, "dry run: nothing was changed")
	} else {
		_, _ = fmt.Fprintf(out, "done: %s\n", strings.Join(r.Done, ", "))
		_, _ = fmt.Fprintf(out, "not done: %s\n", strings.Join(r.NotDone, ", "))
	}
	if r.TurnOff != "" {
		_, _ = fmt.Fprintf(out, "to turn it off again: %s\n", r.TurnOff)
	}
}

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/cutoververify"
	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

const (
	renameRevertTimeout = 30 * time.Second
	renameLookTimeout   = 10 * time.Second
	renameMaskMark      = "••"
	renameGeoOff        = "off"
	renamePendingEnv    = "env"

	renameStatusPlanned = "planned"
	renameStatusStopped = "stopped"
	renameStatusRenamed = "renamed"
	renameStatusKept    = "renamed_old_kept"
	renameStatusDone    = "already_renamed"
)

// renameTransport is replaced in tests; nil uses the default transport.
var renameTransport http.RoundTripper

type renameOpts struct {
	prog, app, from, to        string
	dryRun, yes, keep, proxied bool
	timeout, poll              time.Duration
}

// renameState is everything read from the server that the plan depends on.
type renameState struct {
	app       apiclient.AppResource
	attached  bool
	done      bool
	set       map[string]string // key to new value
	previous  map[string]string // key to the value it has now
	unchecked []string
	emails    []string
	carried   []string
	stops     []string
}

type renameResult struct {
	App        string   `json:"app"`
	From       string   `json:"from"`
	To         string   `json:"to"`
	Status     string   `json:"status"`
	Variables  []string `json:"variables"`
	NotChecked []string `json:"not_checked"`
	NotChanged []string `json:"email_addresses_not_changed"`
	NotCopied  []string `json:"settings_not_copied"`
	Stops      []string `json:"stops"`
}

func runDomainsRename(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 2819ae7a532b
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains rename", "print the result as JSON to stdout and nothing else", stderr)
	o := renameOpts{prog: prog}
	fs.BoolVar(&o.dryRun, "dry-run", false, "show the plan and change nothing")
	fs.BoolVar(&o.yes, "yes", false, "apply the plan without asking")
	fs.BoolVar(&o.keep, "keep-old", false, "leave the old name serving instead of redirecting it")
	fs.BoolVar(&o.proxied, "allow-proxied", false, "go on when <new> resolves to a proxy, after you checked that the proxy sends it to this server")
	fs.DurationVar(&o.timeout, "timeout", defaultWaitTimeout, "give up on each wait after this long")
	fs.DurationVar(&o.poll, "poll", defaultWaitPoll, "how often to ask the control plane while waiting")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains rename <app> <old> <new> [flags]\n\nAdds <new>, waits until it serves over HTTPS, moves the variables that hold <old>,\nrestarts the app, waits until it is healthy, then redirects <old> to <new>.\nIt stops when <old> is protected in a way it cannot prove <new> is too,\nor when it cannot prove that <new> reaches this server.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "domains rename", "an app name, the old domain and the new domain", 3)
	if !ok {
		return exitUsage
	}
	o.app, o.from, o.to = rest[0], strings.ToLower(strings.TrimSuffix(rest[1], ".")), strings.ToLower(strings.TrimSuffix(rest[2], "."))
	if o.from == o.to || strings.Contains(o.from, "*") || strings.Contains(o.to, "*") || o.from == "" || o.to == "" {
		_, _ = fmt.Fprintf(stderr, "%s: the old and new domain must be two different names, without wildcards\n", prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	st, err := inspectRename(ctx, client, o)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, renameError{err})
	}
	res := st.result(o)
	switch {
	case st.done:
		res.Status = renameStatusDone
	case len(st.stops) > 0:
		res.Status = renameStatusStopped
	default:
		res.Status = renameStatusPlanned
	}
	emit := func(code int) int {
		if c := writeScheduledTaskResult(stdout, stderr, of, res, func() { printRenameResult(stdout, o, st, res) }); c != exitOK {
			return c
		}
		return code
	}
	if st.done {
		return emit(exitOK)
	}
	if len(st.stops) > 0 {
		return emit(exitCheckFailed)
	}
	if o.dryRun {
		return emit(exitOK)
	}
	printRenamePlan(stderr, o, st)
	if err := confirmAction(os.Stdin, stderr, "Rename "+o.from+" to "+o.to, o.yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	status, err := applyRename(ctx, client, o, st, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, renameError{midway(err)})
	}
	res.Status = status
	return emit(exitOK)
}

// renameError strips terminal escapes from server text and keeps the error's exit class.
type renameError struct{ err error }

func (e renameError) Error() string {
	return sanitizeServerText(strings.ReplaceAll(e.err.Error(), "\n", ". "))
}
func (e renameError) Unwrap() error { return e.err }

// midway drops a transport error's chain: its generic hint would replace the text that says what was changed.
func midway(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return errors.New(err.Error())
	}
	return err
}

func (s renameState) result(o renameOpts) renameResult {
	return renameResult{
		App: o.app, From: o.from, To: o.to,
		Variables:  sanitizeAll(slices.Sorted(maps.Keys(s.set))),
		NotChecked: sanitizeAll(s.unchecked),
		NotChanged: sanitizeAll(s.emails),
		NotCopied:  sanitizeAll(s.carried),
		Stops:      sanitizeAll(s.stops),
	}
}

func sanitizeAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, sanitizeServerText(v))
	}
	return out
}

// inspectRename only reads. Any read that fails is an error, never "not set".
func inspectRename(ctx context.Context, c *Client, o renameOpts) (renameState, error) {
	st := renameState{set: map[string]string{}, previous: map[string]string{}}
	app, err := c.GetApp(ctx, o.app)
	if err != nil {
		return st, fmt.Errorf("read app %q: %w", o.app, err)
	}
	st.app = app
	has := func(list []string, d string) bool {
		return slices.ContainsFunc(list, func(x string) bool { return strings.EqualFold(x, d) })
	}
	st.attached = has(app.Domains, o.to)
	if !has(app.Domains, o.from) {
		st.stops = append(st.stops, fmt.Sprintf("%s is not a domain of app %s", o.from, o.app))
		return st, nil
	}
	if app.ManagedByStack != "" {
		st.stops = append(st.stops, "this app is a compose service, rename its domain in the stack")
		return st, nil
	}
	if app.Suspended {
		st.stops = append(st.stops, "the app is stopped, so the new name cannot be checked: start it first")
		return st, nil
	}
	sets, err := c.GetAppEnvironmentDomains(ctx, o.app)
	if err != nil {
		return st, fmt.Errorf("read the environment domain sets: %w", err)
	}
	for _, e := range sets.Environments {
		if has(e.Domains, o.from) || has(e.Domains, o.to) || (e.Active && len(e.Domains) > 0) {
			st.stops = append(st.stops, fmt.Sprintf("environment %s has its own domain set, edit that set instead", e.Name))
			return st, nil
		}
	}

	oldRedirect, err := c.GetDomainRedirect(ctx, o.app, o.from)
	if err != nil {
		return st, fmt.Errorf("read the redirect of %s: %w", o.from, err)
	}
	st.scanEnv(o)
	if oldRedirect.Enabled {
		if st.attached && strings.EqualFold(strings.TrimSuffix(oldRedirect.TargetURL, "/"), "https://"+o.to) && len(st.set) == 0 {
			st.done = true
			return st, nil
		}
		st.stops = append(st.stops, o.from+" already redirects somewhere, clear that redirect first")
	}

	if err := st.checkSettings(ctx, c, o); err != nil {
		return st, err
	}

	pending, err := c.GetPendingChanges(ctx, o.app)
	if err != nil {
		return st, fmt.Errorf("read pending changes: %w", err)
	}
	if pending.Pending {
		st.stops = append(st.stops, fmt.Sprintf("saved changes are waiting for a restart (%s) and this command cannot tell whose they are: put them live with %s apps apply %s or change them back, then run this again", describePendingChanges(pending), o.prog, o.app))
	}
	return st, nil
}

func (s *renameState) scanEnv(o renameOpts) {
	unchecked := slices.Clone(s.app.SecretEnv)
	unchecked = append(unchecked, slices.Collect(maps.Keys(s.app.VaultEnv))...)
	for k, v := range s.app.Env {
		if strings.Contains(v, renameMaskMark) {
			unchecked = append(unchecked, k)
			continue
		}
		next, n, email := replaceHost(v, o.from, o.to)
		if email {
			s.emails = append(s.emails, k)
		}
		if n > 0 {
			s.set[k], s.previous[k] = next, v
		}
	}
	slices.Sort(unchecked)
	slices.Sort(s.emails)
	s.unchecked = slices.Compact(unchecked)
}

// renameSettings is one domain's settings as the server reports them.
type renameSettings struct {
	basicAuth bool
	gate      apiclient.DomainAuthGateResource
	waf       apiclient.DomainWAFResource
	policy    trafficpolicy.Policy
	maint     bool
	reach     string
	unknown   []string
	other     []string
}

func readRenameSettings(ctx context.Context, c *Client, app, domain string) (renameSettings, error) {
	var s renameSettings
	var err error
	fail := func(what string) (renameSettings, error) {
		return s, fmt.Errorf("could not read %s of %s, so nothing was changed: %w", what, domain, err)
	}
	basic, err := c.GetDomainBasicAuth(ctx, app, domain)
	if err != nil {
		return fail("basic auth")
	}
	s.basicAuth = basic.Enabled
	if s.gate, err = c.GetDomainAuthGate(ctx, app, domain); err != nil {
		return fail("the login gate")
	}
	if s.waf, err = c.GetDomainWAF(ctx, app, domain); err != nil {
		return fail("the firewall rules")
	}
	policies, err := c.GetDomainPolicies(ctx, app, domain)
	if err != nil {
		return fail("the traffic policies")
	}
	s.policy = policies.Policy
	for _, k := range slices.Sorted(maps.Keys(policies.UpdatedAt)) {
		if !slices.Contains(trafficpolicy.Kinds, k) {
			s.unknown = append(s.unknown, k)
		}
	}
	maint, err := c.GetDomainMaintenance(ctx, app, domain)
	if err != nil {
		return fail("maintenance mode")
	}
	s.maint = maint.Enabled
	reach, err := c.GetDomainReach(ctx, domain)
	if err != nil {
		return fail("the reach mode")
	}
	s.reach = reach.Mode
	tuning, err := c.GetDomainTuning(ctx, app, domain)
	if err != nil {
		return fail("the tuning")
	}
	limits, err := c.GetDomainLimits(ctx, app, domain)
	if err != nil {
		return fail("the limits")
	}
	cert, err := c.GetDomainTLSCert(ctx, app, domain)
	if err != nil {
		return fail("the certificate")
	}
	pages, err := c.GetDomainErrorPages(ctx, app, domain)
	if err != nil {
		return fail("the error pages")
	}
	hidden, err := c.GetDomainSearchVisibility(ctx, app, domain)
	if err != nil {
		return fail("search visibility")
	}
	for _, o := range []struct {
		set  bool
		name string
	}{
		{tuning.Configured, "proxy tuning"},
		{limits.Configured, "request limits"},
		{cert.Enabled, "its own certificate"},
		{len(pages.Pages) > 0, "custom error pages"},
		{hidden.Hidden, "hidden from search engines"},
		{s.policy.Headers != nil, "header rules"},
		{s.policy.Cache != nil, "cache rules"},
		{s.policy.Redirects != nil, "redirect settings"},
	} {
		if o.set {
			s.other = append(s.other, o.name)
		}
	}
	return s, nil
}

// public reports a reach mode that is known to leave the name open to everyone.
func (s renameSettings) public() bool {
	switch domainreach.Mode(s.reach) {
	case domainreach.Direct, domainreach.DNS01, domainreach.Undetermined:
		return true
	}
	return false
}

func sameGate(a, b apiclient.DomainAuthGateResource) bool {
	return a.Enabled == b.Enabled && a.Provider == b.Provider && a.AuthURL == b.AuthURL && a.CheckPath == b.CheckPath &&
		a.TimeoutSeconds == b.TimeoutSeconds && slices.Equal(a.CopyHeaders, b.CopyHeaders) && slices.Equal(a.Allow, b.Allow)
}

// limiting names each setting of old that limits who gets in and is not proven on next.
func (s renameSettings) limiting(next *renameSettings) []string {
	var out []string
	add := func(name string, on bool, same func() bool) {
		if on && (next == nil || !same()) {
			out = append(out, name)
		}
	}
	// A password cannot be read back, so equal basic auth can never be proven.
	add("basic auth", s.basicAuth, func() bool { return false })
	add("a login gate", s.gate.Enabled, func() bool { return sameGate(s.gate, next.gate) })
	add("firewall or rate limit rules", s.waf.WAFEnabled || s.waf.RateLimitEnabled, func() bool {
		a, b := s.waf, next.waf
		a.Domain, b.Domain = "", ""
		return a == b
	})
	geo := s.policy.Geo
	add("country rules", geo != nil && geo.Mode != renameGeoOff,
		func() bool { return reflect.DeepEqual(geo, next.policy.Geo) })
	add("a traffic shield", s.policy.Shield != nil && s.policy.Shield.Enabled,
		func() bool { return reflect.DeepEqual(s.policy.Shield, next.policy.Shield) })
	add("path forwarding rules", s.policy.Forwarders != nil && len(s.policy.Forwarders.Rules) > 0,
		func() bool { return reflect.DeepEqual(s.policy.Forwarders, next.policy.Forwarders) })
	add("maintenance mode", s.maint, func() bool { return next.maint })
	add("reach mode "+s.reach, !s.public(), func() bool { return next.reach == s.reach })
	for _, k := range s.unknown {
		add("a policy this command does not know ("+k+")", true, func() bool { return false })
	}
	return out
}

func (s *renameState) checkSettings(ctx context.Context, c *Client, o renameOpts) error {
	old, err := readRenameSettings(ctx, c, o.app, o.from)
	if err != nil {
		return err
	}
	var next *renameSettings
	if s.attached {
		n, err := readRenameSettings(ctx, c, o.app, o.to)
		if err != nil {
			return err
		}
		redirect, err := c.GetDomainRedirect(ctx, o.app, o.to)
		if err != nil {
			return fmt.Errorf("read the redirect of %s: %w", o.to, err)
		}
		if redirect.Enabled {
			s.stops = append(s.stops, o.to+" redirects somewhere itself, clear that redirect first")
		}
		next = &n
	}
	for _, name := range old.limiting(next) {
		s.stops = append(s.stops, fmt.Sprintf("%s has %s, which %s is not proven to have. Add the name with %s domains add %s %s (it is open until you protect it), set the same protection, then run this again. Basic auth cannot be compared, move it by hand", o.from, name, o.to, o.prog, o.app, o.to))
	}
	s.carried = old.other

	gate, err := c.GetAppLoginGate(ctx, o.app)
	if err != nil {
		return fmt.Errorf("could not read the app login gate, so nothing was changed: %w", err)
	}
	if gate.Enabled && s.attached && !slices.Contains(gate.Domains, o.to) {
		s.stops = append(s.stops, "the app login gate does not cover "+o.to)
	}
	// A gate of its own replaces the app gate on that name.
	if gate.Enabled && next != nil && next.gate.Enabled && !sameGate(old.gate, next.gate) {
		s.stops = append(s.stops, fmt.Sprintf("%s has its own login gate, which replaces the app login gate there and differs from the one on %s", o.to, o.from))
	}
	return nil
}

func applyRename(ctx context.Context, c *Client, o renameOpts, shown renameState, progress io.Writer) (string, error) {
	say := func(format string, args ...any) { _, _ = fmt.Fprintf(progress, format+"\n", args...) }
	again := fmt.Sprintf("%s domains rename %s %s %s", o.prog, o.app, o.from, o.to)
	if o.keep {
		again += " --keep-old"
	}
	if o.proxied {
		again += " --allow-proxied"
	}
	remove := fmt.Sprintf("%s apps domains remove %s %s", o.prog, o.app, o.to)
	stop := func(err error) error {
		return fmt.Errorf("%w. %s stays attached to %s and is open. Continue with: %s. Or take the name off with: %s", err, o.to, o.app, again, remove)
	}

	// Read before anything changes: this is what the new name has to match later.
	old, err := waitAnswer(ctx, c, o, o.from, nil)
	if err != nil {
		return "", fmt.Errorf("nothing was changed, because what %s answers now has to be known first: %w", o.from, err)
	}
	guarded := old.guarded(o.to)
	if guarded && !shown.attached {
		return "", newValidationError("nothing was changed: %s answers %s, so something may protect it that %s would not have. Protect %s the same way, add it with %s domains add %s %s, then run: %s", o.from, old, o.to, o.to, o.prog, o.app, o.to, again)
	}

	if !shown.attached {
		if _, err := c.EditAppDomains(ctx, o.app, apiclient.EditDomainsRequest{Add: []string{o.to}}); err != nil {
			if refused(err) {
				return "", fmt.Errorf("add %s: %w", o.to, err)
			}
			return "", fmt.Errorf("the answer to adding %s was lost, so it may be attached and open: %w. Check with: %s apps domains list %s. Take it off with: %s", o.to, err, o.prog, o.app, remove)
		}
		say("added %s", o.to)
	}

	say("waiting for %s to serve over HTTPS", o.to)
	first, err := waitAnswer(ctx, c, o, o.to, nil)
	if err != nil {
		return "", stop(fmt.Errorf("%w. %s is unchanged", err, o.from))
	}
	if guarded && !first.same(old) {
		return "", stop(newValidationError("%s answers %s but %s answers %s, so the protection is not proven to be the same. %s is unchanged", o.from, old, o.to, first, o.from))
	}

	now, err := inspectRename(ctx, c, o)
	if err != nil {
		return "", stop(fmt.Errorf("check again before changing variables: %w", err))
	}
	if len(now.stops) > 0 {
		return "", stop(newValidationError("stopped, %s is unchanged: %s", o.from, strings.Join(now.stops, "; ")))
	}
	if !maps.Equal(now.set, shown.set) || !maps.Equal(now.previous, shown.previous) || !slices.Equal(now.carried, shown.carried) {
		return "", stop(newValidationError("the app changed since the plan was shown, nothing more was changed"))
	}

	if len(now.set) > 0 {
		if err := moveVariables(ctx, c, o, now, old, say); err != nil {
			return "", stop(err)
		}
	} else if _, err := waitAnswer(ctx, c, o, o.to, &old); err != nil {
		return "", stop(fmt.Errorf("%w. %s is unchanged", err, o.from))
	}

	if o.keep {
		return renameStatusKept, nil
	}
	byHand := fmt.Sprintf("%s domains redirect set %s %s --target https://%s --status 308", o.prog, o.app, o.from, o.to)
	after, err := inspectRename(ctx, c, o)
	if err != nil {
		return "", fmt.Errorf("no redirect set on %s, the check before it failed: %w. %s serves the app. Set the redirect with: %s", o.from, err, o.to, byHand)
	}
	if len(after.stops) > 0 || len(after.set) > 0 {
		return "", newValidationError("no redirect set on %s, the app changed during the rename (%s). Run again: %s. If that stops because the app now refuses %s, set the redirect with: %s", o.from, strings.Join(after.stops, "; "), again, o.from, byHand)
	}
	if _, err := c.SetDomainRedirect(ctx, o.app, o.from, setDomainRedirectRequest{TargetURL: "https://" + o.to, StatusCode: http.StatusPermanentRedirect}); err != nil {
		return "", fmt.Errorf("redirect %s: %w. %s serves the app. Set the redirect with: %s", o.from, err, o.to, byHand)
	}
	say("%s now redirects to %s", o.from, o.to)
	return renameStatusRenamed, nil
}

// refused reports that the request certainly changed nothing. Any other error may be a lost answer.
func refused(err error) bool {
	var conflict *apiclient.EnvVersionConflictError
	var dry *apiclient.DryRunError
	if errors.As(err, &conflict) || errors.As(err, &dry) {
		return true
	}
	var apiErr *apiError
	return errors.As(err, &apiErr) && apiErr.StatusCode >= http.StatusBadRequest && apiErr.StatusCode < http.StatusInternalServerError
}

// moveVariables saves, applies and waits. Any failure after the save puts the old values back.
func moveVariables(ctx context.Context, c *Client, o renameOpts, st renameState, old renameAnswer, say func(string, ...any)) error {
	names := strings.Join(sanitizeAll(slices.Sorted(maps.Keys(st.set))), ", ")
	merged, err := mergeEnv(ctx, c, o.prog, o.app, st.app, envRetry{Disabled: true}, apiclient.EnvMergeRequest{Set: st.set})
	if err != nil {
		if refused(err) {
			return fmt.Errorf("save %s: %w", names, err)
		}
		return fmt.Errorf("the answer to saving %s was lost: %w. %s. No redirect was set", names, err, undoVariables(c, o, st, false))
	}
	say("saved %s", names)
	if len(merged.RebuildKeys) > 0 {
		say("build-time variables, a new build is needed for them: %s", strings.Join(sanitizeAll(merged.RebuildKeys), ", "))
	}

	restarted := false
	err = func() error {
		if err := onlyOurs(ctx, c, o, st); err != nil {
			return err
		}
		if _, err := c.ApplyPendingChanges(ctx, o.app); err != nil {
			restarted = !refused(err)
			return fmt.Errorf("apply the new variables: %w", err)
		}
		restarted = true
		say("restarting %s and waiting until it is healthy", o.app)
		if err := waitApplied(ctx, c, o); err != nil {
			return err
		}
		_, err := waitAnswer(ctx, c, o, o.to, &old)
		return err
	}()
	if err != nil {
		return fmt.Errorf("%w. %s. No redirect was set", err, undoVariables(c, o, st, restarted))
	}
	return nil
}

// foreignChange reports a pending change that is not one of our variables.
func foreignChange(p apiclient.PendingChanges, ours map[string]string) bool {
	return slices.ContainsFunc(p.Changes, func(ch apiclient.PendingChange) bool {
		return ch.Kind != renamePendingEnv || slices.ContainsFunc(ch.Keys, func(k string) bool {
			_, ok := ours[k]
			return !ok
		})
	})
}

// onlyOurs proves that a restart releases the variables this run saved and nothing else.
func onlyOurs(ctx context.Context, c *Client, o renameOpts, st renameState) error {
	pending, err := c.GetPendingChanges(ctx, o.app)
	if err != nil {
		return fmt.Errorf("read pending changes: %w", err)
	}
	if foreignChange(pending, st.set) {
		return newValidationError("somebody else saved a change too (%s) and a restart would release it", describePendingChanges(pending))
	}
	var listed []string
	for _, ch := range pending.Changes {
		listed = append(listed, ch.Keys...)
	}
	app, err := c.GetApp(ctx, o.app)
	if err != nil {
		return fmt.Errorf("read app: %w", err)
	}
	for _, k := range slices.Sorted(maps.Keys(st.set)) {
		if app.Env[k] != st.set[k] {
			return newValidationError("somebody else changed %s at the same time", k)
		}
		if !slices.Contains(listed, k) {
			return newValidationError("the server has no record of the variables %s runs with now, so it cannot tell when %s is live. Redeploy the app once, that creates the record", o.app, k)
		}
	}
	return nil
}

// undoVariables saves the old values again and says what happened. It restarts only when the
// new values may be live and nothing of somebody else would go live with the old ones.
func undoVariables(c *Client, o renameOpts, st renameState, restarted bool) string {
	ctx, cancel := context.WithTimeout(context.Background(), renameRevertTimeout)
	defer cancel()
	list := func(m map[string]string) string { return strings.Join(slices.Sorted(maps.Keys(m)), ", ") }
	restart := fmt.Sprintf("%s apps restart %s", o.prog, o.app)
	failed := func(err error) string {
		return fmt.Sprintf("Putting the old values back failed (%v): check %s yourself, then run %s", err, list(st.set), restart)
	}
	app, err := c.GetApp(ctx, o.app)
	if err != nil {
		return failed(err)
	}
	back := map[string]string{}
	for k, v := range st.set {
		// A value somebody else changed meanwhile is theirs.
		if app.Env[k] == v {
			back[k] = st.previous[k]
		}
	}
	if len(back) == 0 {
		return "No variable holds a value this run saved, so none was put back"
	}
	if _, err := mergeEnv(ctx, c, o.prog, o.app, app, envRetry{Attempts: envRetriesDefault}, apiclient.EnvMergeRequest{Set: back}); err != nil {
		return failed(err)
	}
	saved := "The old values of " + list(back) + " are saved again"
	if !restarted {
		return saved + " and the app was not restarted. It may still be listed as waiting for a restart"
	}
	// A variable change without key names is the mark our own save left, not somebody else's change.
	pending, err := c.GetPendingChanges(ctx, o.app)
	if err != nil {
		return fmt.Sprintf("%s, but the app was not restarted because pending changes could not be read (%v). Run %s", saved, err, restart)
	}
	if foreignChange(pending, back) {
		return fmt.Sprintf("%s, but the app was not restarted because other saved changes would go live too (%s). Review them, then run %s", saved, describePendingChanges(pending), restart)
	}
	if _, err := c.RestartApp(ctx, o.app); err != nil {
		return fmt.Sprintf("%s, but the restart failed (%v). Run %s", saved, err, restart)
	}
	return fmt.Sprintf("%s and a restart was requested. Whether the app is healthy again is not known yet, check %s deploys and logs", saved, o.prog)
}

// waitApplied waits until nothing is pending: the server records a release as applied only once it passed readiness.
func waitApplied(ctx context.Context, c *Client, o renameOpts) error {
	return pollRename(ctx, o, func(ctx context.Context) (bool, string, error) {
		p, err := c.GetPendingChanges(ctx, o.app)
		if err != nil {
			return false, "", err
		}
		return !p.Pending, "the app did not become healthy with the new variables", nil
	})
}

// renameAnswer is what a name answers to GET / over HTTPS.
type renameAnswer struct {
	status int
	// host and path say where a redirect goes; host is empty when it stays on the name.
	host, path string
}

func (a renameAnswer) String() string {
	switch {
	case a.status/100 != 3:
		return fmt.Sprintf("status %d", a.status)
	case a.host == "":
		return fmt.Sprintf("status %d to its own %s", a.status, a.path)
	}
	return fmt.Sprintf("status %d to %s", a.status, a.host)
}

// guarded reports an answer an access rule or an access proxy may have given instead of the app.
func (a renameAnswer) guarded(to string) bool {
	return a.status == http.StatusUnauthorized || a.status == http.StatusForbidden || (a.host != "" && a.host != to)
}

func (a renameAnswer) same(b renameAnswer) bool {
	if a.status/100 != b.status/100 {
		return false
	}
	switch a.status / 100 {
	case 3:
		return a.host == b.host && (a.host != "" || a.path == b.path)
	case 4:
		return a.status == b.status
	}
	return true
}

// waitAnswer waits until a name serves over HTTPS and its answer is known. With want, the new
// name also has to answer the same and must not send visitors back to the old one.
func waitAnswer(ctx context.Context, c *Client, o renameOpts, domain string, want *renameAnswer) (renameAnswer, error) {
	var got renameAnswer
	err := pollRename(ctx, o, func(ctx context.Context) (bool, string, error) {
		rep, err := c.DomainVerify(ctx, domain, nil)
		if err != nil {
			return false, "", err
		}
		status, ok := servedStatus(rep)
		if !ok {
			return false, domain + " is not serving over HTTPS yet: " + rep.Summary, nil
		}
		if domain == o.to && !o.proxied && !dnsPointsHere(rep) {
			return false, "", newValidationError("%s answers through a proxy, so it is not proven that it reaches this server. Check that the proxy sends it to this server, then add --allow-proxied", domain)
		}
		got = renameAnswer{status: status}
		if status/100 == 3 {
			loc, err := readRedirect(ctx, domain)
			if err != nil {
				return false, fmt.Sprintf("%s answers %d and where it leads could not be read from here: %v", domain, status, err), nil
			}
			got.path = loc.EscapedPath()
			if host := strings.ToLower(strings.TrimSuffix(loc.Hostname(), ".")); host != domain {
				got.host = host
			}
		}
		switch {
		case want == nil:
			return true, "", nil
		case got.host == o.from:
			return false, fmt.Sprintf("%s redirects back to %s, so a redirect would loop and take both names down", o.to, o.from), nil
		case want.host != o.to && !got.same(*want):
			return false, fmt.Sprintf("%s answers %s while %s answered %s", o.to, got, o.from, *want), nil
		}
		return true, "", nil
	})
	return got, err
}

// readRedirect asks the name itself, because the server's check does not report where HTTPS redirects lead.
func readRedirect(ctx context.Context, domain string) (*url.URL, error) {
	client := &http.Client{Timeout: renameLookTimeout, Transport: apiclient.UserAgentTransport(renameTransport, cliUserAgent()), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+domain+"/", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req) //nolint:gosec // the operator names their own domain
	if err != nil {
		return nil, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode/100 != 3 {
		return nil, fmt.Errorf("it answered %d here", resp.StatusCode)
	}
	loc, err := resp.Location()
	if err != nil {
		return nil, err
	}
	if loc.Hostname() == "" {
		return nil, errors.New("the redirect names no host")
	}
	return loc, nil
}

func pollRename(ctx context.Context, o renameOpts, check func(context.Context) (bool, string, error)) error {
	ctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	last := "no answer from the control plane"
	for {
		done, why, err := check(ctx)
		var apiErr *apiError
		var stop *validationError
		switch {
		case err == nil && done:
			return nil
		case err == nil:
			last = why
		case errors.As(err, &stop):
			return err
		case errors.As(err, &apiErr) && apiErr.StatusCode < http.StatusInternalServerError && apiErr.StatusCode != http.StatusTooManyRequests:
			return err
		case ctx.Err() == nil:
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out after %s: %s", o.timeout, last)
		case <-time.After(o.poll):
		}
	}
}

// servedStatus reports the HTTPS status, and whether the name has a trusted certificate and answers without a server error.
func servedStatus(rep apiclient.DomainVerifyReport) (int, bool) {
	passed := 0
	status := 0
	for _, l := range rep.Lines {
		if l.ID != cutoververify.LineCertificate && l.ID != cutoververify.LineResponse {
			continue
		}
		// An unreachable name reports these lines as a warning that was "not checked".
		if l.Verdict == cutoververify.Fail || strings.HasPrefix(l.Detail, "not checked") {
			return 0, false
		}
		passed++
		if l.ID == cutoververify.LineResponse {
			_, _ = fmt.Sscanf(l.Detail, "status %d", &status)
		}
	}
	return status, passed == 2 && status > 0
}

// dnsPointsHere is false for a proxied name: its origin may be another server.
func dnsPointsHere(rep apiclient.DomainVerifyReport) bool {
	return slices.ContainsFunc(rep.Lines, func(l cutoververify.Line) bool {
		return l.ID == cutoververify.LineDNS && l.Verdict == cutoververify.Pass
	})
}

// replaceHost swaps whole host names only. Email addresses are reported, not rewritten.
func replaceHost(value, from, to string) (out string, n int, email bool) {
	lower := asciiLower(value)
	from = asciiLower(from)
	var b strings.Builder
	last := 0
	for i := 0; ; {
		j := strings.Index(lower[i:], from)
		if j < 0 {
			break
		}
		start := i + j
		end := start + len(from)
		i = start + 1
		if !hostStartsAt(lower, start) || !hostEndsAt(lower, end) {
			continue
		}
		if start > 0 && lower[start-1] == '@' {
			token := lower[strings.LastIndexAny(lower[:start], " ,;\"'")+1 : start]
			if !strings.Contains(token, "://") {
				email = true
				continue
			}
		}
		b.WriteString(value[last:start])
		b.WriteString(to)
		last, i = end, end
		n++
	}
	b.WriteString(value[last:])
	return b.String(), n, email
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

func hostByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c >= 0x80
}

func hostStartsAt(s string, i int) bool {
	if i == 0 || !hostByte(s[i-1]) && s[i-1] != '.' {
		return true
	}
	// A URL-encoded "//" or "@" ends in a hex letter or digit.
	return i >= 3 && s[i-3] == '%' && (s[i-2:i] == "2f" || s[i-2:i] == "40")
}

func hostEndsAt(s string, i int) bool {
	if i >= len(s) {
		return true
	}
	if s[i] == '.' {
		return i+1 >= len(s) || !hostByte(s[i+1])
	}
	return !hostByte(s[i])
}

func printRenamePlan(out io.Writer, o renameOpts, st renameState) {
	list := func(in []string) string { return strings.Join(sanitizeAll(in), ", ") }
	_, _ = fmt.Fprintf(out, "Rename %s to %s on app %s\n", o.from, o.to, o.app)
	if !st.attached {
		_, _ = fmt.Fprintf(out, "  add %s and wait until it serves over HTTPS\n", o.to)
	}
	if o.proxied {
		_, _ = fmt.Fprintf(out, "  --allow-proxied: it is not proven that %s reaches this server, another server could answer there\n", o.to)
	}
	if o.dryRun {
		_, _ = fmt.Fprintf(out, "  not checked in a dry run: what %s answers now. The real run stops if something in front may protect it\n", o.from)
	}
	if len(st.set) > 0 {
		_, _ = fmt.Fprintf(out, "  replace the old name in: %s (restarts the app)\n", list(slices.Sorted(maps.Keys(st.set))))
	} else {
		_, _ = fmt.Fprintln(out, "  no variable to change")
	}
	switch {
	case !o.keep:
		_, _ = fmt.Fprintf(out, "  redirect %s to https://%s\n", o.from, o.to)
	case len(st.set) > 0:
		_, _ = fmt.Fprintf(out, "  keep %s serving (the app may reject it once its variables name %s)\n", o.from, o.to)
	default:
		_, _ = fmt.Fprintf(out, "  keep %s serving\n", o.from)
	}
	if len(st.unchecked) > 0 {
		_, _ = fmt.Fprintf(out, "  not checked (masked or secret): %s\n", list(st.unchecked))
	}
	if len(st.emails) > 0 {
		_, _ = fmt.Fprintf(out, "  email addresses left as they are in: %s\n", list(st.emails))
	}
	if len(st.carried) > 0 {
		_, _ = fmt.Fprintf(out, "  settings of %s that %s does not get: %s\n", o.from, o.to, list(st.carried))
	}
	_, _ = fmt.Fprintf(out, "  change yourself: callback addresses at login providers, webhooks at other services, an app.yaml that names %s, and access rules outside this server\n", o.from)
}

func printRenameResult(out io.Writer, o renameOpts, st renameState, res renameResult) {
	switch res.Status {
	case renameStatusDone:
		_, _ = fmt.Fprintf(out, "nothing to do: %s already redirects to %s\n", o.from, o.to)
	case renameStatusStopped:
		_, _ = fmt.Fprintln(out, "stopped, nothing was changed:")
		for _, s := range res.Stops {
			_, _ = fmt.Fprintf(out, "  %s\n", s)
		}
	case renameStatusPlanned:
		printRenamePlan(out, o, st)
		_, _ = fmt.Fprintln(out, "nothing was changed (dry run)")
	case renameStatusKept:
		_, _ = fmt.Fprintf(out, "%s serves the app, %s is left as it was\n", o.to, o.from)
	default:
		_, _ = fmt.Fprintf(out, "renamed %s to %s\n", o.from, o.to)
	}
}

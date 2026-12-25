package api

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/mail"
	"github.com/glincker/levelrail/internal/mail/demo"
	"github.com/glincker/levelrail/internal/maildelivery"
	"github.com/glincker/levelrail/internal/mailrecords"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	mailNoAppMessage = "no mail app is installed, install the mail-mox template first"
	// mailCheckTimeout ends the record checks; the port 25 test adds time for its own setting.
	mailCheckTimeout = 40 * time.Second
)

// mailDeliveryState is kept in memory only: after a restart the checks run again.
type mailDeliveryState struct {
	mu   sync.Mutex
	apps map[string]*mailDeliveryApp
	run  singleflight.Group
}

type mailDeliveryApp struct {
	// checks holds the last check per set of domains its caller could not read.
	checks map[string]*mailDeliveryCheck
	// connect is the last port 25 and block list result, the same for every caller.
	connect   []maildelivery.Check
	connectAt time.Time
	watch     maildelivery.Watch
	// retried is the last retry per slot, retriedIDs per message.
	retried    map[string]time.Time
	retriedIDs map[int64]time.Time
	// failing is what the last queue read showed; unread counts watch reads in a row that failed.
	failing []maildelivery.Message
	unread  int
}

// with runs fn on the app's state under the lock.
func (s *mailDeliveryState) with(app string, fn func(*mailDeliveryApp)) {
	// ref: a7a1100665f3
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.apps == nil {
		s.apps = map[string]*mailDeliveryApp{}
	}
	if s.apps[app] == nil {
		s.apps[app] = &mailDeliveryApp{checks: map[string]*mailDeliveryCheck{}, retried: map[string]time.Time{}, retriedIDs: map[int64]time.Time{}}
	}
	fn(s.apps[app])
}

// observe keeps the newest queue read for the attention feed.
func (s *mailDeliveryState) observe(app string, q maildelivery.Queue) {
	s.with(app, func(a *mailDeliveryApp) {
		a.unread, a.failing = 0, nil
		for _, g := range q.Groups {
			a.failing = append(a.failing, g.Messages...)
		}
	})
}

// missedRead counts a failed read of the watch; page views do not count, or a few reloads would raise an alarm.
func (s *mailDeliveryState) missedRead(app string) {
	s.with(app, func(a *mailDeliveryApp) { a.unread++ })
}

// mailDNSFix is a request for the mail DNS plan, limited to the records that are wrong.
type mailDNSFix struct {
	mailrecords.Spec
	Only []string `json:"only"`
}

type mailDeliveryCheck struct {
	CheckedAt time.Time            `json:"checked_at"`
	Checks    []maildelivery.Check `json:"checks"`
	// Fixes are record specs for the mail DNS plan, one per sending domain with a wrong or missing record.
	Fixes []mailDNSFix `json:"fixes"`
	// Partial is true when the server has more sending domains than one check reads.
	Partial bool `json:"partial"`
}

// mailDeliveryFollow says what became of the messages a caller asked about.
type mailDeliveryFollow struct {
	Asked   int `json:"asked"`
	Left    int `json:"left"`
	Sending int `json:"sending"`
	Waiting int `json:"waiting"`
	Failed  int `json:"failed"`
}

type mailDeliveryResponse struct {
	App   string             `json:"app"`
	Queue maildelivery.Queue `json:"queue"`
	// Check is nil until a delivery check has run since the last restart.
	Check  *mailDeliveryCheck   `json:"check"`
	Broken []maildelivery.Check `json:"broken"`
	// CanAct is false when the mail server has no calls to retry or give up.
	CanAct             bool                `json:"can_act"`
	RetryWindowMinutes int                 `json:"retry_window_minutes"`
	Follow             *mailDeliveryFollow `json:"follow,omitempty"`
}

// mailDeliveryTarget picks the mail app first and then checks the caller on the
// picked name, so leaving out ?app= is never a way around the app's policy.
func (rt *Router) mailDeliveryTarget(w http.ResponseWriter, r *http.Request, app string) (mail.Engine, store.DesiredService, bool) {
	svc, found, err := rt.pickMailApp(r, app)
	if err != nil {
		rt.internalError(w, "api: mail delivery: list services", err)
		return nil, svc, false
	}
	if !found {
		writeError(w, http.StatusNotFound, mailNoAppMessage)
		return nil, svc, false
	}
	if rt.mail.demo == nil && !rt.authorizeMailApp(w, r, svc.Name) {
		return nil, svc, false
	}
	return rt.mailEngineFor(w, r, svc.Name)
}

// refuseMailAgent refuses agent tokens: the path names no app, so the agent gates cannot judge it.
func (rt *Router) refuseMailAgent(w http.ResponseWriter, r *http.Request) bool {
	agent := agentNameFrom(r.Context()) != ""
	if !agent {
		rec, err := rt.callerTokenRecord(r)
		if err != nil {
			rt.internalError(w, "api: mail delivery: resolve token", err)
			return true
		}
		agent = rec != nil && rec.AgentName != ""
	}
	if agent {
		writeError(w, http.StatusForbidden, "agent tokens cannot act on the mail queue, ask a person to do it")
	}
	return agent
}

func (rt *Router) mailDeliveryLimit(ctx context.Context) int {
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeyMailDeliveryQueueLimit)
}

// readMailQueue lists and groups the queue and remembers it for the attention feed.
func (rt *Router) readMailQueue(ctx context.Context, e mail.Engine, app string) (maildelivery.Queue, error) {
	limit := rt.mailDeliveryLimit(ctx)
	list, err := mail.ListQueue(ctx, e, limit)
	if err != nil {
		return maildelivery.Queue{}, err
	}
	q := maildelivery.GroupQueue(list, limit)
	rt.mail.delivery.observe(app, q)
	return q, nil
}

// handleMailDelivery shows the mail queue grouped by cause. With ids it also says what became of those messages.
func (rt *Router) handleMailDelivery(w http.ResponseWriter, r *http.Request) {
	ids, err := parseQueueIDs(r.URL.Query().Get("ids"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "ids must be a comma separated list of queue ids")
		return
	}
	e, svc, ok := rt.mailDeliveryTarget(w, r, r.URL.Query().Get("app"))
	if !ok {
		return
	}
	limit := rt.mailDeliveryLimit(r.Context())
	if len(ids) > limit {
		writeError(w, http.StatusBadRequest, "at most "+strconv.Itoa(limit)+" messages can be followed at once")
		return
	}
	q, err := rt.readMailQueue(r.Context(), e, svc.Name)
	if err != nil {
		rt.mailEngineError(w, "list the queue", err)
		return
	}
	actor, canAct := e.(mail.QueueActor)
	out := mailDeliveryResponse{App: svc.Name, Queue: q, CanAct: canAct}
	if canAct && len(ids) > 0 {
		left, err := actor.QueueEntries(r.Context(), ids)
		if err != nil {
			rt.mailEngineError(w, "read the followed messages", err)
			return
		}
		out.Follow = followMail(ids, left, time.Now())
	}
	hidden, err := rt.hiddenMailDomains(r)
	if err != nil {
		rt.internalError(w, "api: mail delivery: domain visibility", err)
		return
	}
	window := rt.mailRetryWindow(r.Context())
	out.RetryWindowMinutes = int(window / time.Minute)
	now := time.Now()
	rt.mail.delivery.with(svc.Name, func(a *mailDeliveryApp) {
		out.Check = a.checks[hiddenKey(hidden)].visible(hidden)
		out.Broken = visibleMailChecks(a.watch.Broken(), hidden)
		for i, g := range out.Queue.Groups {
			if at := a.retryAt(g, window); at.After(now) {
				out.Queue.Groups[i].RetryAt = &at
			}
		}
	})
	writeJSON(w, http.StatusOK, out)
}

// retryAt is when a message of the group may be sent again, in the past when one may go now.
func (a *mailDeliveryApp) retryAt(g maildelivery.Group, window time.Duration) time.Time {
	first, found := time.Time{}, false
	for _, m := range g.Messages {
		if at := a.retriedIDs[m.ID].Add(window); !m.Hold && (!found || at.Before(first)) {
			first, found = at, true
		}
	}
	if at := a.retried[g.Cause].Add(window); at.After(first) {
		return at
	}
	return first
}

// hiddenKey names what a caller cannot see, so callers with the same view share a check.
func hiddenKey(hidden map[string]bool) string {
	return strings.Join(slices.Sorted(maps.Keys(hidden)), ",")
}

func followMail(ids []int64, left []mail.QueueEntry, now time.Time) *mailDeliveryFollow {
	f := &mailDeliveryFollow{Asked: len(ids), Left: len(ids) - len(left)}
	for _, m := range left {
		switch {
		case m.Sending:
			f.Sending++
		case m.NextAttempt.After(now):
			// The engine moves the next attempt ahead only when one was made.
			f.Failed++
		default:
			f.Waiting++
		}
	}
	return f
}

// parseQueueIDs reads a comma separated id list without duplicates.
func parseQueueIDs(raw string) ([]int64, error) {
	var out []int64
	for _, s := range strings.Split(raw, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 {
			return nil, errors.New("not a queue id")
		}
		out = append(out, n)
	}
	return uniqueQueueIDs(out), nil
}

func uniqueQueueIDs(ids []int64) []int64 {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return slices.Compact(ids)
}

// hiddenMailDomains are sending domains of teams the caller cannot read.
func (rt *Router) hiddenMailDomains(r *http.Request) (map[string]bool, error) {
	if rt.mail.boxes == nil || rt.mail.demo != nil {
		return nil, nil
	}
	all, err := rt.mail.boxes.ListMailDomains(r.Context())
	if err != nil {
		return nil, err
	}
	hidden := map[string]bool{}
	for _, d := range all {
		hidden[strings.ToLower(d.Domain)] = true
	}
	seen, err := rt.visibleMailDomains(r, rt.mail.boxes)
	if err != nil {
		return nil, err
	}
	for _, d := range seen {
		delete(hidden, strings.ToLower(d.Domain))
	}
	return hidden, nil
}

func visibleMailChecks(in []maildelivery.Check, hidden map[string]bool) []maildelivery.Check {
	out := []maildelivery.Check{}
	for _, c := range in {
		if !hidden[strings.ToLower(c.Target)] {
			out = append(out, c)
		}
	}
	return out
}

// visible copies the check without domains the caller cannot read; nil stays nil.
func (c *mailDeliveryCheck) visible(hidden map[string]bool) *mailDeliveryCheck {
	if c == nil {
		return nil
	}
	out := &mailDeliveryCheck{CheckedAt: c.CheckedAt, Partial: c.Partial, Checks: visibleMailChecks(c.Checks, hidden), Fixes: []mailDNSFix{}}
	for _, s := range c.Fixes {
		if !hidden[strings.ToLower(s.Domain)] {
			out.Fixes = append(out.Fixes, s)
		}
	}
	return out
}

type mailDeliveryCheckRequest struct {
	App string `json:"app,omitempty"`
}

type mailDeliveryCheckResponse struct {
	App string `json:"app"`
	mailDeliveryCheck
}

// handleMailDeliveryCheck handles POST /api/v1/mail/delivery/check. The caller
// names no host: the only receiver contacted is one the queue holds mail for.
func (rt *Router) handleMailDeliveryCheck(w http.ResponseWriter, r *http.Request) {
	if rt.refuseMailAgent(w, r) {
		return
	}
	var req mailDeliveryCheckRequest
	if err := decodeJSONBodyLimit(r, &req, 1<<12); err != nil {
		writeError(w, http.StatusBadRequest, errBadBody)
		return
	}
	e, svc, ok := rt.mailDeliveryTarget(w, r, req.App)
	if !ok {
		return
	}
	hidden, err := rt.hiddenMailDomains(r)
	if err != nil {
		rt.internalError(w, "api: mail delivery check: domain visibility", err)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	view := hiddenKey(hidden)
	// One run for everybody who asks at the same time, and none within the cooldown.
	v, err, _ := rt.mail.delivery.run.Do(svc.Name+"|"+view, func() (any, error) {
		var last *mailDeliveryCheck
		rt.mail.delivery.with(svc.Name, func(a *mailDeliveryApp) { last = a.checks[view] })
		cooldown := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyMailDeliveryCheckCooldown)) * time.Second
		if last != nil && time.Since(last.CheckedAt) < cooldown {
			return last, nil
		}
		connect := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyMailDeliveryConnect)) * time.Second
		// Port 25 takes two rounds of a lookup and a connection each.
		ctx, cancel := context.WithTimeout(ctx, mailCheckTimeout+4*connect)
		defer cancel()
		q, qerr := rt.readMailQueue(ctx, e, svc.Name)
		res, err := rt.runMailDeliveryCheck(ctx, e, svc, q, hidden)
		if err != nil {
			return nil, err
		}
		res.Checks = append(res.Checks, rt.sharedConnectChecks(ctx, svc, q, qerr, connect, cooldown)...)
		res.CheckedAt = time.Now().UTC()
		rt.mail.delivery.with(svc.Name, func(a *mailDeliveryApp) {
			maps.DeleteFunc(a.checks, func(_ string, c *mailDeliveryCheck) bool { return time.Since(c.CheckedAt) >= cooldown })
			a.checks[view] = res
			covered := []string{maildelivery.CheckPort25, maildelivery.CheckBlockList}
			if !res.Partial && view == "" {
				covered = append(covered, maildelivery.RecordCheckIDs()...)
			}
			a.watch.Observe(res.Checks, covered...)
		})
		return res, nil
	})
	if err != nil {
		rt.mailEngineError(w, "list its domains", err)
		return
	}
	res, _ := v.(*mailDeliveryCheck)
	writeJSON(w, http.StatusOK, mailDeliveryCheckResponse{App: svc.Name, mailDeliveryCheck: *res.visible(hidden)})
}

// runMailDeliveryCheck reads the records of the sending domains the caller may
// see, domains with stuck mail first.
func (rt *Router) runMailDeliveryCheck(ctx context.Context, e mail.Engine, svc store.DesiredService, q maildelivery.Queue, hidden map[string]bool) (*mailDeliveryCheck, error) {
	domains, err := e.Domains(ctx)
	if err != nil {
		return nil, err
	}
	domains = slices.DeleteFunc(slices.Clone(domains), func(d mail.Domain) bool { return hidden[strings.ToLower(d.Name)] })
	stuck := map[string]int{}
	for _, g := range q.Groups {
		for _, m := range g.Messages {
			stuck[m.SenderDomain]++
		}
	}
	slices.SortStableFunc(domains, func(a, b mail.Domain) int {
		return cmp.Compare(stuck[strings.ToLower(b.Name)], stuck[strings.ToLower(a.Name)])
	})
	_, host := mailNames(svc.Env)
	if rt.mail.demo != nil {
		host = "mail." + demo.DefaultDomain
	}
	relay := mailEnvValue(svc.Env, "MAIL_SMARTHOST_HOST") != ""
	limit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyMailDeliveryCheckDomains)
	out := &mailDeliveryCheck{Checks: []maildelivery.Check{}, Fixes: []mailDNSFix{}}
	if len(domains) > limit {
		out.Partial, domains = true, domains[:limit]
	}
	v4, v6 := rt.mailHostAddrs(ctx, host)
	if rt.mail.demo != nil {
		v4 = demo.MailIPv4
	}
	perDomain := make([][]maildelivery.Check, len(domains))
	specs := make([]mailrecords.Spec, len(domains))
	var wg sync.WaitGroup
	for i, d := range domains {
		wg.Go(func() {
			perDomain[i], specs[i] = rt.checkMailDomain(ctx, e, maildelivery.Sender{Domain: strings.ToLower(d.Name), MailHost: host, IPs: publicAddrs(v4, v6), Relay: relay})
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for i, checks := range perDomain {
		var only []string
		for _, c := range checks {
			if c.ID == maildelivery.CheckReverse {
				// Every domain shares the server address, so its reverse name is listed once.
				if relay || seen[c.Target] {
					continue
				}
				seen[c.Target] = true
			}
			if kind := strings.ToUpper(c.ID); c.Fixable && !slices.Contains(only, kind) {
				only = append(only, kind)
			}
			out.Checks = append(out.Checks, c)
		}
		// With a relay the right SPF record names the relay, which Levelrail does not know.
		if len(only) > 0 && !relay {
			spec := specs[i]
			spec.IPv4, spec.IPv6 = v4, v6
			out.Fixes = append(out.Fixes, mailDNSFix{Spec: spec, Only: only})
		}
	}
	return out, nil
}

// checkMailDomain checks one sending domain against the key the server signs with.
func (rt *Router) checkMailDomain(ctx context.Context, e mail.Engine, s maildelivery.Sender) ([]maildelivery.Check, mailrecords.Spec) {
	spec := mailrecords.Spec{Domain: s.Domain, MailHost: s.MailHost}
	keys, err := e.DKIMKeys(ctx, s.Domain)
	if len(keys) > 0 {
		// Large receivers all read RSA keys, not all of them read ed25519.
		key := keys[0]
		if i := slices.IndexFunc(keys, func(k mail.DKIMKey) bool { return strings.Contains(strings.ToLower(k.TXT), "k=rsa") }); i >= 0 {
			key = keys[i]
		}
		spec.DKIMSelector, spec.DKIMPublicKey = key.Selector, key.PublicKey
	}
	s.Selector, s.PublicKey = spec.DKIMSelector, spec.DKIMPublicKey
	checks := maildelivery.Domain(ctx, rt.mailResolver(), s)
	if err != nil {
		for i := range checks {
			if checks[i].ID == "dkim" {
				checks[i].Fixable = false
				checks[i].Status, checks[i].Message = maildelivery.StatusUnknown, "The signing key could not be read from the mail server."
			}
		}
	}
	return checks, spec
}

func publicAddrs(list ...string) []netip.Addr {
	var out []netip.Addr
	for _, s := range list {
		if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, a)
		}
	}
	return out
}

// mailHostAddrs returns the first public IPv4 and IPv6 address of the mail host, "" when there is none.
func (rt *Router) mailHostAddrs(ctx context.Context, host string) (v4, v6 string) {
	if host == "" {
		return "", ""
	}
	ips, err := rt.mailResolver().LookupHost(ctx, host)
	if err != nil {
		return "", ""
	}
	for _, s := range ips {
		a, err := netip.ParseAddr(s)
		if err != nil || !a.IsGlobalUnicast() || a.IsPrivate() {
			continue
		}
		if a.Unmap().Is4() {
			v4 = cmp.Or(v4, a.Unmap().String())
		} else {
			v6 = cmp.Or(v6, a.String())
		}
	}
	return v4, v6
}

// sharedConnectChecks runs mailConnectChecks at most once per cooldown and app,
// so callers with different views do not contact other people's servers more often.
func (rt *Router) sharedConnectChecks(ctx context.Context, svc store.DesiredService, q maildelivery.Queue, qerr error, timeout, cooldown time.Duration) []maildelivery.Check {
	v, _, _ := rt.mail.delivery.run.Do("connect|"+svc.Name, func() (any, error) {
		var last []maildelivery.Check
		rt.mail.delivery.with(svc.Name, func(a *mailDeliveryApp) {
			if time.Since(a.connectAt) < cooldown {
				last = a.connect
			}
		})
		if last != nil {
			return last, nil
		}
		out := rt.mailConnectChecks(ctx, svc, q, qerr, timeout)
		rt.mail.delivery.with(svc.Name, func(a *mailDeliveryApp) { a.connect, a.connectAt = out, time.Now() })
		return out, nil
	})
	out, _ := v.([]maildelivery.Check)
	return out
}

// mailConnectChecks tests port 25 and the block lists, or says why it did not.
func (rt *Router) mailConnectChecks(ctx context.Context, svc store.DesiredService, q maildelivery.Queue, qerr error, timeout time.Duration) []maildelivery.Check {
	port := maildelivery.Check{ID: maildelivery.CheckPort25, Status: maildelivery.StatusSkipped}
	switch {
	case rt.mail.demo != nil:
		port.Status, port.Message = maildelivery.StatusUnknown, "Demo data: no mail server is contacted."
		return []maildelivery.Check{port}
	case mailEnvValue(svc.Env, "MAIL_SMARTHOST_HOST") != "":
		port.Message = "Mail leaves through a relay, so port 25, the reverse name and block lists of this server do not matter."
		return []maildelivery.Check{port}
	case !rt.isLocalNode(svc.NodeID):
		port.Status, port.Message = maildelivery.StatusUnknown, "The mail server runs on another server, so port 25 was not tested from here."
	case qerr != nil:
		port.Status, port.Message = maildelivery.StatusUnknown, "The queue could not be read, so there was no receiving server to test with."
	default:
		probe := maildelivery.Probe{
			Resolver: rt.mailResolver(), Dial: (&net.Dialer{}).DialContext,
			Timeout: timeout,
		}
		domains := port25Domains(q)
		// Two are the least that can tell a blocked port from one slow receiver.
		if limit := max(2, rt.runtimeSettings.Limit(ctx, runtimesettings.KeyMailDeliveryCheckDomains)); len(domains) > limit {
			domains = domains[:limit]
		}
		port = probe.Port25(ctx, domains)
	}
	out := []maildelivery.Check{port}
	_, host := mailNames(svc.Env)
	ipv4, _ := rt.mailHostAddrs(ctx, host)
	for _, list := range rt.runtimeSettings.List(ctx, runtimesettings.KeyMailDeliveryBlockLists) {
		if ipv4 == "" {
			out = append(out, maildelivery.Check{ID: maildelivery.CheckBlockList, Target: list, Status: maildelivery.StatusUnknown,
				Message: "The mail host name has no public IPv4 address to look up."})
			continue
		}
		out = append(out, maildelivery.BlockList(ctx, rt.mailResolver(), list, ipv4))
	}
	return out
}

// port25Domains lists receiving domains: one that could not be reached, then
// one that already answered over SMTP, then the others in the same order.
func port25Domains(q maildelivery.Queue) []string {
	var silent, answered []string
	for _, g := range q.Groups {
		for _, d := range g.Domains {
			switch g.Cause {
			case maildelivery.CausePort25, maildelivery.CauseUnknown:
				silent = append(silent, d.Domain)
			default:
				answered = append(answered, d.Domain)
			}
		}
	}
	var out []string
	add := func(list []string) {
		for _, d := range list {
			if !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	add(silent[:min(1, len(silent))])
	add(answered[:min(1, len(answered))])
	add(silent)
	add(answered)
	return out
}

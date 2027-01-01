package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/mail/demo"
	"github.com/glincker/levelrail/internal/maildelivery"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	attentionMailStuck       = attention.KindMailStuck
	attentionMailRecordWrong = attention.KindMailRecordWrong
	attentionMailQueueUnread = attention.KindMailQueueUnread

	mailWatchStartDelay = time.Minute
	// mailUnreadBeforeItem lets one failed read pass, for example during a restart.
	mailUnreadBeforeItem = 2
)

// startMailDeliveryWatch runs the slow check while the mail module is on.
func (rt *Router) startMailDeliveryWatch(ctx context.Context) {
	// ref: e0389828f037
	every := func(ctx context.Context) time.Duration {
		return time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyMailDeliveryWatch)) * time.Minute
	}
	footprint.AfterVar(ctx, mailWatchStartDelay, every, func(ctx context.Context) {
		if every(ctx) <= 0 {
			rt.mail.delivery.clearWatch()
			return
		}
		rt.watchMailDelivery(ctx)
	})
}

// clearWatch forgets what the watch saw; a switched off watch must not keep an old alarm up.
func (s *mailDeliveryState) clearWatch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.apps {
		a.watch, a.failing, a.unread = maildelivery.Watch{}, nil, 0
	}
}

// watchMailDelivery only reads: the queue and public DNS. It has no caller, so
// it changes nothing and never connects to a receiving server.
func (rt *Router) watchMailDelivery(ctx context.Context) {
	svcs := []store.DesiredService{{Name: demo.AppName}}
	if rt.mail.demo == nil {
		list, err := rt.apps.ListDesiredServices(ctx)
		if err != nil {
			rt.logger.Warn("api: mail delivery watch: list services failed", slog.String("error", err.Error()))
			return
		}
		svcs = slices.DeleteFunc(list, func(s store.DesiredService) bool { return !rt.isInstanceMailApp(ctx, s) })
	}
	for _, svc := range svcs {
		rt.watchMailApp(ctx, svc)
	}
	rt.mail.delivery.keep(svcs)
}

func (rt *Router) watchMailApp(ctx context.Context, svc store.DesiredService) {
	ctx, cancel := context.WithTimeout(ctx, mailCheckTimeout)
	defer cancel()
	build := rt.mail.engine
	if build == nil {
		build = rt.defaultMailEngine
	}
	if rt.mail.demo != nil {
		build = rt.mail.demo.engineFactory
	}
	e, err := build(ctx, svc.Name)
	if errors.Is(err, errMailEngineMissing) {
		// A stopped mail server has its own status; there is no queue to judge.
		rt.mail.delivery.observe(svc.Name, maildelivery.Queue{})
		return
	}
	if err != nil {
		rt.mail.delivery.missedRead(svc.Name)
		return
	}
	q, err := rt.readMailQueue(ctx, e, svc.Name)
	if err != nil {
		rt.mail.delivery.missedRead(svc.Name)
		rt.logger.Warn("api: mail delivery watch: queue not read", slog.String("app", svc.Name), slog.String("error", err.Error()))
	}
	res, err := rt.runMailDeliveryCheck(ctx, e, svc, q, nil)
	if err != nil {
		rt.logger.Warn("api: mail delivery watch: records not checked", slog.String("app", svc.Name), slog.String("error", err.Error()))
		return
	}
	// Port 25 and the block lists are not looked at here, so their last result stays.
	covered := maildelivery.RecordCheckIDs()
	if res.Partial {
		covered = nil
	}
	rt.mail.delivery.with(svc.Name, func(a *mailDeliveryApp) { a.watch.Observe(res.Checks, covered...) })
}

// keep forgets apps that are gone.
func (s *mailDeliveryState) keep(svcs []store.DesiredService) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name := range s.apps {
		if !slices.ContainsFunc(svcs, func(d store.DesiredService) bool { return d.Name == name }) {
			delete(s.apps, name)
		}
	}
}

type mailAttention struct {
	app     string
	unread  int
	failing []maildelivery.Message
	broken  []maildelivery.Check
	wrong   []maildelivery.Check
}

// mailDeliveryAttentionItems reads the last watch result, under the same rules as the delivery view.
func (rt *Router) mailDeliveryAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	if !hasAbility(abilities, AbilityReadSensitive) || !experimental.Enabled(experimental.Mail) {
		return nil
	}
	var seen []mailAttention
	st := &rt.mail.delivery
	st.mu.Lock()
	for name, a := range st.apps {
		seen = append(seen, mailAttention{app: name, unread: a.unread, failing: slices.Clone(a.failing), broken: a.watch.Broken(), wrong: a.watch.Wrong()})
	}
	st.mu.Unlock()
	if len(seen) == 0 {
		return nil
	}
	slices.SortFunc(seen, func(a, b mailAttention) int { return strings.Compare(a.app, b.app) })
	hidden, err := rt.hiddenMailDomains(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: mail domains failed", slog.String("error", err.Error()))
		return nil
	}
	if rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyMailDeliveryWatch) <= 0 {
		return nil
	}
	stuckAfter := time.Duration(rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyMailDeliveryStuck)) * time.Minute
	var out []attention.Item
	for _, s := range seen {
		if rt.mail.demo == nil {
			if denied, err := rt.firstDeniedRef(r, AbilityRead, []resourceRef{appRef(s.app)}); err != nil || denied != nil {
				continue
			}
		}
		out = append(out, s.items(hidden, now.Add(-stuckAfter))...)
	}
	return out
}

func (s mailAttention) items(hidden map[string]bool, before time.Time) []attention.Item {
	var out []attention.Item
	add := func(kind, subject, title, detail, action string, count int) {
		it := feedItem(attention.Warning, kind, subject, detail, map[string]string{"count": strconv.Itoa(count), "name": subject})
		it.Title, it.Action, it.Link, it.Command = title, action, "/mail?queue=true", attention.ClientCommand+" mail delivery --app "+attention.ShellArg(s.app)
		out = append(out, it)
	}
	if s.unread >= mailUnreadBeforeItem {
		add(attentionMailQueueUnread, s.app, "The mail queue of "+s.app+" could not be read",
			"Whether mail is stuck is not known.", "Check the mail server", s.unread)
	}
	causes, senders := map[string]int{}, map[string]bool{}
	total, top := 0, ""
	for _, m := range s.failing {
		if m.Hold || m.Queued.After(before) {
			continue
		}
		total++
		senders[m.SenderDomain] = true
		causes[m.Cause]++
		if n := causes[m.Cause]; top == "" || n > causes[top] {
			top = m.Cause
		}
	}
	if total > 0 {
		add(attentionMailStuck, s.app, fmt.Sprintf("%d messages are stuck in the mail queue", total),
			"Most common cause: "+maildelivery.Summary(top)+".", "See why and fix it", total)
		out[len(out)-1].Params["cause"] = top
	}
	// Without a memory of better times, as after a restart, a wrong record still counts when its mail is stuck.
	broken := map[string]bool{}
	for _, c := range s.broken {
		broken[c.ID+"|"+c.Target] = true
	}
	var targets []string
	wentWrong, details := map[string]bool{}, map[string][]string{}
	for _, c := range visibleMailChecks(s.wrong, hidden) {
		was := broken[c.ID+"|"+c.Target]
		// The reverse name, port 25 and block lists belong to the server, so to all stuck mail.
		ofDomain := slices.Contains([]string{"mx", "spf", "dkim", "dmarc"}, c.ID)
		if !was && (total == 0 || (ofDomain && !senders[strings.ToLower(c.Target)])) {
			continue
		}
		if details[c.Target] == nil {
			targets = append(targets, c.Target)
		}
		wentWrong[c.Target] = wentWrong[c.Target] || was
		details[c.Target] = append(details[c.Target], c.Message)
	}
	for _, t := range targets {
		title := "A mail setting of " + t + " is wrong while mail is stuck"
		if wentWrong[t] {
			title = "A mail setting of " + t + " was right and is now wrong"
		}
		add(attentionMailRecordWrong, t, title, strings.Join(details[t], " "), "Look at the delivery check", len(details[t]))
	}
	return out
}

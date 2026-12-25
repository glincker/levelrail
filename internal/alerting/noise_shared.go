package alerting

import (
	"context"
	"strings"
	"time"
)

// firingApp is one app behind a rule that watches every app, with what is wrong with it.
type firingApp struct {
	app     string
	notices []string
	value   float64
}

// heldApp is why one app's part of a shared alert waits.
type heldApp struct {
	app, outcome, silenceID, detail string
}

const (
	// releasedDetail starts the history detail of a notice sent after a hold; restoreHeld reads it back.
	releasedDetail = "released after "
	// partialDetail starts the detail of a failed send that at least one channel took.
	partialDetail = "another channel took the notice"
	// appsDetail ends the detail of a shared rule's row, so a restart knows which apps it covered.
	appsDetail = "apps: "
)

func addFiringApp(list []firingApp, app, notice string) []firingApp {
	// ref: 6c152afbf0c3
	for i := range list {
		if list[i].app == app {
			list[i].notices = append(list[i].notices, notice)
			list[i].value++
			return list
		}
	}
	return append(list, firingApp{app: app, notices: []string{notice}, value: 1})
}

func appNames(apps []firingApp) []string {
	out := make([]string, len(apps))
	for i, a := range apps {
		out[i] = a.app
	}
	return out
}

func withAppsDetail(detail string, names ...string) string {
	apps := appsDetail + strings.Join(names, ", ")
	if detail == "" {
		return apps
	}
	return detail + "; " + apps
}

func appsFromDetail(detail string) []string {
	i := strings.LastIndex(detail, appsDetail)
	if i < 0 {
		return nil
	}
	return strings.Split(detail[i+len(appsDetail):], ", ")
}

// oneNoticePerApp keeps crash loop notices apart: they are routed by app, so one must not name another team's app.
func oneNoticePerApp(k Kind) bool { return k == KindCrashloop }

// cover says whether one app's part of a shared alert must wait right now.
func (n *NoiseControl) cover(ctx context.Context, r Rule, app string, now time.Time) (heldApp, bool) {
	r.Subject = app
	sc := n.describe(ctx, r)
	if hit, ok := n.silencedBy(ctx, sc.ac, now); ok {
		return heldApp{app: app, outcome: OutcomeSilenced, silenceID: hit.id, detail: hit.detail}, true
	}
	if r.Kind != KindCrashloop {
		return heldApp{}, false
	}
	if sc.nodeOffline {
		return heldApp{app: app, outcome: OutcomeInhibited, detail: "node " + firstNonEmpty(sc.ac.NodeName, sc.ac.NodeID) + " is offline"}, true
	}
	if sc.sleeping {
		return heldApp{app: app, outcome: OutcomeInhibited, detail: "app is asleep by design; sent if it is still firing after it wakes"}, true
	}
	return heldApp{}, false
}

// fullyMuted is true when nobody would hear r firing now: its app is silenced, or every firing app is covered.
func (n *NoiseControl) fullyMuted(ctx context.Context, sc alertScope, r Rule, now time.Time) bool {
	if len(r.firing) > 0 {
		loud, _ := n.splitCovered(ctx, r, now)
		return len(loud) == 0
	}
	_, muted := n.silencedBy(ctx, sc.ac, now)
	return muted
}

func (n *NoiseControl) splitCovered(ctx context.Context, r Rule, now time.Time) (loud []firingApp, muted []heldApp) {
	for _, a := range r.firing {
		if h, ok := n.cover(ctx, r, a.app, now); ok {
			muted = append(muted, h)
		} else {
			loud = append(loud, a)
		}
	}
	return loud, muted
}

// narrow rewrites a shared event so that it is only about apps.
func (n *NoiseControl) narrow(ctx context.Context, ev Event, apps []firingApp) Event {
	r := ev.Rule
	r.firing = apps
	var lines []string
	value := 0.0
	for _, a := range apps {
		lines = append(lines, a.notices...)
		value += a.value
	}
	if r.Kind == KindCrashloop || r.Kind == KindThreshold {
		value = apps[0].value
	}
	r.LastValue = &value
	if oneNoticePerApp(r.Kind) {
		r.Subject = apps[0].app
	}
	switch r.Kind {
	case KindDomainNotResolving, KindDomainTrafficDrop:
		ev.DomainHealthNotices = lines
	case KindAppUnhealthy:
		ev.BackupMissingNotice = appUnhealthyPrefix + strings.Join(lines, "; ")
	default:
		ev.BackupMissingNotice = strings.Join(lines, "; ")
	}
	ev.Rule = r
	if n.enrich != nil {
		n.enrich(ctx, &ev)
	}
	return ev
}

// rowScope names the app in history when a shared event is about one app only.
func (n *NoiseControl) rowScope(ctx context.Context, r Rule, names []string) alertScope {
	r.Subject = ""
	if len(names) == 1 {
		r.Subject = names[0]
	}
	return n.describe(ctx, r)
}

// holdApps adds apps to the hold of ev's rule and records each one that was not waiting yet.
func (n *NoiseControl) holdApps(ctx context.Context, ev Event, apps []heldApp, now time.Time) {
	if len(apps) == 0 {
		return
	}
	id := ev.Rule.ID
	var fresh []heldApp
	n.mu.Lock()
	sup, ok := n.suppressed[id]
	if !ok {
		sup = suppression{ev: ev, outcome: apps[0].outcome, silenceID: apps[0].silenceID}
	}
	if sup.waiting == nil {
		sup.waiting = map[string]heldApp{}
	}
	sup.buffered = false
	for _, h := range apps {
		if _, waiting := sup.waiting[h.app]; !waiting {
			fresh = append(fresh, h)
			if h.detail == "" {
				// An app nobody muted must not wait for the retries of another one.
				sup.tries, sup.nextTry = 0, time.Time{}
			}
		}
		sup.waiting[h.app] = h
		delete(n.seen[id], h.app)
	}
	n.suppressed[id] = sup
	n.mu.Unlock()
	for _, h := range fresh {
		if h.detail == "" {
			continue // Not muted itself: the sweep of this tick sends it.
		}
		n.record(ctx, n.rowScope(ctx, ev.Rule, []string{h.app}), ev.Rule, EventFired, h.outcome, withAppsDetail(h.detail, h.app), h.silenceID, nil, now)
	}
}

// markSeen notes the apps a delivered notice was about. The caller holds n.mu.
func (n *NoiseControl) markSeen(id string, apps []firingApp, now time.Time) {
	if n.seen[id] == nil {
		n.seen[id] = map[string]time.Time{}
	}
	for _, a := range apps {
		n.seen[id][a.app] = now
	}
}

// besideHold queues a loud app next to a muted one of the same rule, so that it is sent on its own.
func besideHold(apps []firingApp) []heldApp {
	out := make([]heldApp, len(apps))
	for i, a := range apps {
		out[i] = heldApp{app: a.app, outcome: OutcomeSilenced}
	}
	return out
}

// deliverShared is deliver for a rule that watches every app: muted apps wait, the others are sent.
func (n *NoiseControl) deliverShared(ctx context.Context, ev Event, event string, now time.Time, send SendFunc) {
	r := ev.Rule
	loud, muted := n.splitCovered(ctx, r, now)
	if len(loud) > 0 && event == EventFired && n.quietNow(ctx, r, now) {
		for _, a := range loud {
			muted = append(muted, heldApp{app: a.app, outcome: OutcomeQuiet, detail: "channel quiet hours; sent when they end if still firing"})
		}
		loud = nil
	}
	n.holdApps(ctx, ev, muted, now)
	if len(loud) == 0 {
		return
	}
	n.mu.Lock()
	_, held := n.suppressed[r.ID]
	n.mu.Unlock()
	if rest := loud[1:]; oneNoticePerApp(r.Kind) && len(rest) > 0 {
		if held {
			n.holdApps(ctx, ev, besideHold(rest), now)
		}
		loud = loud[:1]
	}
	out := n.narrow(ctx, ev, loud)
	if n.groupWindow(ctx) > 0 && event == EventFired {
		n.mu.Lock()
		n.groups.add(targetKey(r)+"|"+r.ResourceID, out, now)
		n.mu.Unlock()
		return
	}
	n.sendNow(ctx, n.rowScope(ctx, r, appNames(loud)), out, event, "", now, send)
}

// refreshHeld keeps a held alert equal to what is wrong now. On a shared rule it also looks at apps
// that started firing after the first notice. Call it on every tick the rule keeps firing.
func (n *NoiseControl) refreshHeld(ctx context.Context, ev Event, now time.Time) {
	id := ev.Rule.ID
	n.mu.Lock()
	sup, held := n.suppressed[id]
	if len(ev.Rule.firing) == 0 {
		if held {
			if !hasDetail(ev) && hasDetail(sup.ev) {
				old := sup.ev
				old.Rule = ev.Rule
				ev = old
			}
			sup.ev = ev
			n.suppressed[id] = sup
		}
		n.mu.Unlock()
		return
	}
	forget := n.cfg.FlapWindow
	if forget <= 0 {
		forget = DefaultFlapWindow
	}
	firing := map[string]bool{}
	var fresh []firingApp
	for _, a := range ev.Rule.firing {
		firing[a.app] = true
		_, waiting := sup.waiting[a.app]
		if _, seen := n.seen[id][a.app]; seen {
			n.seen[id][a.app] = now
		} else if !waiting {
			fresh = append(fresh, a)
		}
	}
	for app := range sup.waiting {
		if !firing[app] {
			delete(sup.waiting, app)
		}
	}
	for app, last := range n.seen[id] {
		if !firing[app] && now.Sub(last) >= forget {
			delete(n.seen[id], app)
		}
	}
	if held {
		sup.ev = ev
		n.suppressed[id] = sup
	}
	n.mu.Unlock()

	probe := ev.Rule
	probe.firing = fresh
	loud, muted := n.splitCovered(ctx, probe, now)
	hadHold := held
	n.holdApps(ctx, ev, muted, now)
	n.mu.Lock()
	sup, held = n.suppressed[id]
	if len(muted) > 0 && !hadHold {
		sup.told = true // The rule already went out for another app, so its end must be told too.
		n.suppressed[id] = sup
	}
	n.mu.Unlock()
	if held {
		n.holdApps(ctx, ev, besideHold(loud), now)
	}
	n.mu.Lock()
	if sup, ok := n.suppressed[id]; ok && len(sup.waiting) == 0 {
		delete(n.suppressed, id)
	}
	n.mu.Unlock()
}

// recheckShared sends the waiting apps that nothing mutes any more and keeps the rest.
func (n *NoiseControl) recheckShared(ctx context.Context, sup suppression, now time.Time, send SendFunc) {
	r := sup.ev.Rule
	n.mu.Lock()
	waiting := make(map[string]heldApp, len(sup.waiting))
	for app, h := range sup.waiting {
		waiting[app] = h
	}
	queued := n.groups.has(r.ID)
	n.mu.Unlock()
	if queued {
		return
	}
	var ready []firingApp
	for _, a := range r.firing {
		h, ok := waiting[a.app]
		if !ok {
			continue
		}
		if c, muted := n.cover(ctx, r, a.app, now); muted && (c.outcome == OutcomeSilenced || h.outcome == OutcomeInhibited || h.detail == "") {
			continue
		}
		ready = append(ready, a)
	}
	if len(ready) == 0 || n.quietNow(ctx, r, now) {
		return
	}
	batches := [][]firingApp{ready}
	if oneNoticePerApp(r.Kind) {
		batches = batches[:0]
		for i := range ready {
			batches = append(batches, ready[i:i+1])
		}
	}
	for _, apps := range batches {
		out := n.narrow(ctx, sup.ev, apps)
		out.released = waiting[apps[0].app].outcome
		if n.queueRelease(ctx, out, now) {
			return
		}
		n.sendNow(ctx, n.rowScope(ctx, r, appNames(apps)), out, EventFired, releasedDetail+out.released, now, send)
	}
}

// queueRelease puts a released alert into its group. The hold stays until the group is sent.
func (n *NoiseControl) queueRelease(ctx context.Context, ev Event, now time.Time) bool {
	if n.groupWindow(ctx) <= 0 {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.groups.add(targetKey(ev.Rule)+"|"+ev.Rule.ResourceID, ev, now)
	if sup, ok := n.suppressed[ev.Rule.ID]; ok {
		sup.buffered = true
		n.suppressed[ev.Rule.ID] = sup
	}
	return true
}

// settle drops what was held once a notice about it got out, and backs off before the next try otherwise.
func (n *NoiseControl) settle(ev Event, delivered bool, outcome string) {
	if ev.Resolved {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	id := ev.Rule.ID
	if delivered && len(ev.Rule.firing) > 0 {
		n.markSeen(id, ev.Rule.firing, ev.sentAt)
	}
	sup, ok := n.suppressed[id]
	if !ok {
		return
	}
	sup.buffered = false
	switch {
	case !delivered && ev.released == "":
	case !delivered:
		sup.lastTry = outcome
		// Two apps released in one tick are one try.
		if !ev.sentAt.Before(sup.nextTry) {
			sup.nextTry = ev.sentAt.Add(releaseBackoff[min(sup.tries, len(releaseBackoff)-1)])
			sup.tries++
		}
	case len(ev.Rule.firing) == 0:
		delete(n.suppressed, id)
		return
	default:
		sup.told, sup.lastTry = true, ""
		for _, a := range ev.Rule.firing {
			delete(sup.waiting, a.app)
		}
		if len(sup.waiting) == 0 {
			delete(n.suppressed, id)
			return
		}
	}
	n.suppressed[id] = sup
}

// heldAgain is true when a routed channel refuses a held alert for the same reason as on its last try.
func (n *NoiseControl) heldAgain(ruleID, channelID string, reason error) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	sup, ok := n.suppressed[ruleID]
	if !ok {
		return false
	}
	if sup.heldRoutes[channelID] == reason.Error() {
		return true
	}
	if sup.heldRoutes == nil {
		sup.heldRoutes = map[string]string{}
	}
	sup.heldRoutes[channelID] = reason.Error()
	n.suppressed[ruleID] = sup
	return false
}

// forgetGone stops retrying a release whose rule was removed, disabled or switched off.
func (n *NoiseControl) forgetGone(live map[string]bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for id, sup := range n.suppressed {
		if !live[id] && sup.lastTry != "" {
			delete(n.suppressed, id)
		}
	}
	for id := range n.seen {
		if !live[id] {
			delete(n.seen, id)
		}
	}
}

// hasDetail is true when ev says what is wrong, beyond its rule.
func hasDetail(ev Event) bool {
	for _, s := range []string{ev.TaskFailureNotice, ev.BackupMissingNotice, ev.VersionSkewNotice, ev.SLONotice, ev.LogNotice} {
		if s != "" {
			return true
		}
	}
	return len(ev.CertNotices)+len(ev.CertFacts)+len(ev.PatchNotices)+len(ev.DiskSpaceNotices)+len(ev.NodeOfflineNotices)+len(ev.NodeCertNotices)+
		len(ev.ResourceUsageNotices)+len(ev.DomainHealthNotices)+len(ev.BudgetNotices) > 0
}

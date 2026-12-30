package alerting

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type catchupSender struct {
	sent     []string
	err      error
	audience PushAudience
	link     PushLink
}

func (s *catchupSender) SendSystemNotice(ctx context.Context, c NotificationChannel, text string) error {
	s.audience, s.link = PushAudienceFrom(ctx), PushLinkFrom(ctx)
	s.sent = append(s.sent, c.ID+"|"+text)
	return s.err
}

type catchupFixture struct {
	t      *testing.T
	db     *DB
	sender *catchupSender
	watch  *ChannelWatch
	n      int
}

func newCatchupFixture(t *testing.T) *catchupFixture {
	t.Helper()
	db := newTestDeployNotifyDB(t)
	c := NotificationChannel{ID: "chn_a", Name: "Ops", Kind: NotifySlack, NotifyURL: "https://hooks.example/x", Enabled: true}
	if err := db.SaveNotificationChannel(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	sender := &catchupSender{}
	w := NewChannelWatch(db, sender, func(context.Context) int { return 3 }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return &catchupFixture{t: t, db: db, sender: sender, watch: w}
}

func (f *catchupFixture) deliver(ok bool) {
	f.t.Helper()
	f.n++
	d := NotificationDelivery{ID: "ndl_" + strconv.Itoa(f.n), ChannelID: "chn_a", Trigger: "alert-fired", Success: ok}
	if err := f.db.RecordNotificationDelivery(context.Background(), d); err != nil {
		f.t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if err := f.watch.Check(context.Background(), "chn_a"); err != nil {
		f.t.Fatal(err)
	}
}

func (f *catchupFixture) alert(id, outcome string, firing bool) {
	f.t.Helper()
	ctx := context.Background()
	r := Rule{ID: id, Name: "Rule " + id, Kind: KindCrashloop, ResourceID: "service:web", ChannelID: "chn_a", Enabled: true, RestartCountThreshold: 3}
	if err := f.db.SaveRule(ctx, r); err != nil {
		f.t.Fatal(err)
	}
	now := time.Now()
	if err := f.db.UpdateState(ctx, id, nil, nil, firing, now, nil); err != nil {
		f.t.Fatal(err)
	}
	e := HistoryEntry{At: now, RuleID: id, RuleName: r.Name, RuleKind: string(r.Kind), ResourceID: r.ResourceID, App: "web",
		Event: EventFired, Outcome: outcome, Detail: "secret detail", ChannelID: "chn_a"}
	if err := f.db.RecordHistory(ctx, e); err != nil {
		f.t.Fatal(err)
	}
}

func (f *catchupFixture) miss(id string, firing bool) {
	f.t.Helper()
	f.alert(id, OutcomeFailed, firing)
	f.deliver(false)
}

func TestChannelCatchup_OneSummaryOfMissedAlerts(t *testing.T) {
	f := newCatchupFixture(t)
	f.deliver(true)
	f.miss("a", false)
	f.miss("b", true)
	f.miss("c", false)
	f.deliver(true)
	f.deliver(true)
	if len(f.sender.sent) != 1 {
		t.Fatalf("want one summary, got %v", f.sender.sent)
	}
	got := f.sender.sent[0]
	for _, want := range []string{"3 alerts did not reach it", "Still firing: Rule b (web).", "Newest: Rule c (web)", catchupInboxCommand} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q: %s", want, got)
		}
	}
	if strings.Contains(got, "secret detail") {
		t.Errorf("summary carries alert detail: %s", got)
	}
}

func TestChannelCatchup_FailedSummaryIsNotRetried(t *testing.T) {
	f := newCatchupFixture(t)
	f.sender.err = errors.New("status 500")
	f.miss("a", true)
	f.miss("b", true)
	f.miss("c", true)
	f.deliver(true)
	f.deliver(true)
	if len(f.sender.sent) != 1 {
		t.Fatalf("want one attempt, got %v", f.sender.sent)
	}
}

func TestChannelCatchup_HeldInQuietHoursThenSentOnce(t *testing.T) {
	f := newCatchupFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	quiet := QuietHours{ChannelID: "chn_a", Start: now.Add(-time.Hour).Format(quietClockLayout), End: now.Add(time.Hour).Format(quietClockLayout), Enabled: true}
	if err := f.db.SetChannelQuietHours(ctx, quiet); err != nil {
		t.Fatal(err)
	}
	f.miss("a", true)
	f.miss("b", true)
	f.miss("c", true)
	f.deliver(true)
	if len(f.sender.sent) != 0 {
		t.Fatalf("sent during quiet hours: %v", f.sender.sent)
	}
	if err := f.db.DeleteChannelQuietHours(ctx, "chn_a"); err != nil {
		t.Fatal(err)
	}
	f.deliver(true)
	f.deliver(true)
	if len(f.sender.sent) != 1 || !strings.Contains(f.sender.sent[0], "3 alerts") {
		t.Fatalf("want one held summary, got %v", f.sender.sent)
	}
}

func TestChannelCatchup_NoTotalWhenSendsHaveNoRow(t *testing.T) {
	f := newCatchupFixture(t)
	f.miss("a", false)
	f.deliver(false)
	f.deliver(false)
	f.deliver(true)
	if len(f.sender.sent) != 1 || !strings.Contains(f.sender.sent[0], "Some alerts did not reach it") {
		t.Fatalf("want a summary without a total, got %v", f.sender.sent)
	}
}

func TestChannelCatchup_PushGoesToAdminsOnly(t *testing.T) {
	f := newCatchupFixture(t)
	f.miss("a", true)
	f.miss("b", true)
	f.miss("c", true)
	if err := f.db.RecordNotificationDelivery(context.Background(), NotificationDelivery{ID: "ndl_ok", ChannelID: "chn_a", Trigger: "alert-fired", Success: true}); err != nil {
		t.Fatal(err)
	}
	ctx := WithPushLink(WithPushAudience(context.Background(), PushAudience{AppName: "web"}), PushLink{URL: "/apps/web/alerts"})
	if err := f.watch.Check(ctx, "chn_a"); err != nil {
		t.Fatal(err)
	}
	if len(f.sender.sent) != 1 || f.sender.audience != (PushAudience{}) || f.sender.link != (PushLink{}) {
		t.Fatalf("sent %v, audience %+v, link %+v", f.sender.sent, f.sender.audience, f.sender.link)
	}
}

func (f *catchupFixture) setChannel(kind NotifyKind, projectID string) {
	f.t.Helper()
	c := NotificationChannel{ID: "chn_a", Name: "Ops", Kind: kind, NotifyURL: "https://hooks.example/x", Enabled: true, ProjectID: projectID}
	if err := f.db.SaveNotificationChannel(context.Background(), c); err != nil {
		f.t.Fatal(err)
	}
}

func TestChannelCatchup_ProjectChannelNamesOnlyItsProject(t *testing.T) {
	// fakeRoutes puts every app in project p2.
	for _, tt := range []struct {
		name, project string
		wired         bool
		want          int
	}{{"own project", "p2", true, 1}, {"other project", "p1", true, 0}, {"no owner lookup", "p2", false, 0}} {
		t.Run(tt.name, func(t *testing.T) {
			f := newCatchupFixture(t)
			f.setChannel(NotifySlack, tt.project)
			if tt.wired {
				f.watch.WithAppOwners(fakeRoutes{})
			}
			f.miss("a", true)
			f.miss("b", true)
			f.miss("c", true)
			f.deliver(true)
			if len(f.sender.sent) != tt.want {
				t.Fatalf("want %d summaries, got %v", tt.want, f.sender.sent)
			}
		})
	}
}

func TestChannelCatchup_PagingNeedsSomethingFiring(t *testing.T) {
	for _, kind := range []NotifyKind{NotifyPagerDuty, NotifyOpsgenie} {
		for firing, want := range map[bool]int{false: 0, true: 1} {
			f := newCatchupFixture(t)
			f.setChannel(kind, "")
			f.miss("a", firing)
			f.miss("b", false)
			f.miss("c", false)
			f.deliver(true)
			if len(f.sender.sent) != want {
				t.Fatalf("%s firing %v: got %v", kind, firing, f.sender.sent)
			}
		}
	}
}

type heldStore struct {
	noDeliveryStore
	triggers *[]string
}

func (s heldStore) RecordNotificationDelivery(_ context.Context, d NotificationDelivery) error {
	*s.triggers = append(*s.triggers, d.ChannelID+" "+d.Trigger)
	return nil
}

func TestChannelCatchup_HeldRouteIsNotAFailure(t *testing.T) {
	var got []string
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	src := fakeRoutes{routes: []store.AlertRoute{{ID: "1", ChannelID: "a", Enabled: true}}}
	e := &Engine{logger: logger, rules: heldStore{triggers: &got}, newNotifier: func(Rule) Notifier { return failingChannel{} }}
	e.SetAlertRouting(src, src)
	e.noise = NewNoiseControl(NoiseConfig{RateLimit: 1, RateWindow: time.Hour}, nil, nil, logger)
	for range 2 {
		if err := e.sendEvent(context.Background(), Event{Rule: Rule{ID: "default-x", ResourceID: "service:web"}}); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"a alert-fired", "a " + triggerAlertHeld}; !slices.Equal(got, want) {
		t.Fatalf("triggers = %v, want %v", got, want)
	}

	f := newCatchupFixture(t)
	for i := range 4 {
		d := NotificationDelivery{ID: "ndl_h" + strconv.Itoa(i), ChannelID: "chn_a", Trigger: triggerAlertHeld, Error: "quiet hours"}
		if err := f.db.RecordNotificationDelivery(context.Background(), d); err != nil {
			t.Fatal(err)
		}
	}
	if streak, _, err := f.db.ChannelFailStreak(context.Background(), "chn_a", 3); err != nil || streak != 0 {
		t.Fatalf("streak = %d, err %v", streak, err)
	}
}

func TestChannelWatch_FallbackPushGoesToAdminsOnly(t *testing.T) {
	f := newCatchupFixture(t)
	ok := NotificationChannel{ID: "chn_b", Name: "Push", Kind: NotifyWebpush, Enabled: true}
	if err := f.db.SaveNotificationChannel(context.Background(), ok); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		d := NotificationDelivery{ID: "ndl_f" + strconv.Itoa(i), ChannelID: "chn_a", Trigger: "alert-fired"}
		if err := f.db.RecordNotificationDelivery(context.Background(), d); err != nil {
			t.Fatal(err)
		}
	}
	ctx := WithPushLink(WithPushAudience(context.Background(), PushAudience{AppName: "web"}), PushLink{URL: "/apps/web/alerts"})
	if err := f.watch.Check(ctx, "chn_a"); err != nil {
		t.Fatal(err)
	}
	if len(f.sender.sent) != 1 || f.sender.audience != (PushAudience{}) || f.sender.link != (PushLink{}) {
		t.Fatalf("sent %v, audience %+v, link %+v", f.sender.sent, f.sender.audience, f.sender.link)
	}
}

func TestChannelCatchup_DatabaseRuleFollowsItsOwnerApp(t *testing.T) {
	for _, tt := range []struct {
		name, project, owner string
		want                 int
	}{{"own project", "p2", "web", 1}, {"other project", "p1", "web", 0}, {"no owner", "p2", "", 0}} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			f := newCatchupFixture(t)
			f.setChannel(NotifySlack, tt.project)
			f.watch.WithAppOwners(fakeRoutes{})
			r := Rule{ID: "db", Name: "DB", Kind: KindThreshold, ResourceID: "database:main", OwnerApp: tt.owner, ChannelID: "chn_a", Enabled: true}
			if err := f.db.SaveRule(ctx, r); err != nil {
				t.Fatal(err)
			}
			for range 3 {
				e := HistoryEntry{At: time.Now(), RuleID: r.ID, RuleName: r.Name, RuleKind: string(r.Kind), ResourceID: r.ResourceID,
					Event: EventFired, Outcome: OutcomeFailed, ChannelID: "chn_a"}
				if err := f.db.RecordHistory(ctx, e); err != nil {
					t.Fatal(err)
				}
				f.deliver(false)
			}
			f.deliver(true)
			if len(f.sender.sent) != tt.want {
				t.Fatalf("want %d summaries, got %v", tt.want, f.sender.sent)
			}
		})
	}
}

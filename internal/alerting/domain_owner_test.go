package alerting

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

type fixedOwner struct{ app string }

func (f *fixedOwner) DomainAppOwnerOf(context.Context, string) (string, bool, error) {
	return f.app, f.app != "", nil
}

type memRules struct {
	RuleStore
	saved Rule
}

func (m *memRules) ReplaceRule(_ context.Context, _, next Rule) (bool, error) {
	m.saved = next
	return true, nil
}

func (m *memRules) GetRule(context.Context, string) (*Rule, error) {
	r := m.saved
	r.OwnEnabled = r.Enabled
	return &r, nil
}

func (m *memRules) UpdateState(context.Context, string, *time.Time, *time.Time, bool, time.Time, *float64) error {
	return nil
}

func TestDomainRuleRetiredAfterHostMoves(t *testing.T) {
	t.Parallel()
	ctx, now := context.Background(), time.Now()
	owner, rules := &fixedOwner{app: "web"}, &memRules{}
	e := &Engine{rules: rules, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	e.SetDomainOwners(owner, rules)
	var reported []string
	e.SetOnAutoDisabled(func(_ context.Context, r Rule, app, reason string) {
		reported = append(reported, r.ID+" "+app+" "+reason)
	})

	r := Rule{ID: "r1", ResourceID: "domain:a.example.com", Enabled: true}
	rules.saved = r
	if retired, err := e.retireMovedDomainRule(ctx, r, now); err != nil || retired || rules.saved.Labels[LabelDomainOwner] != "web" {
		t.Fatalf("first pass: retired=%v err=%v rule=%+v", retired, err, rules.saved)
	}
	r = rules.saved
	owner.app = "other"
	retired, err := e.retireMovedDomainRule(ctx, r, now)
	if err != nil || !retired || rules.saved.Enabled || rules.saved.Labels[LabelDisabledReason] == "" {
		t.Fatalf("after move: retired=%v err=%v rule=%+v", retired, err, rules.saved)
	}
	if want := "r1 web " + rules.saved.Labels[LabelDisabledReason]; len(reported) != 1 || reported[0] != want {
		t.Fatalf("auto-disable must be reported once: %q", reported)
	}
}

func TestDomainRuleKeptWhileHostHasNoOwnerAndAfterReenable(t *testing.T) {
	t.Parallel()
	ctx, now := context.Background(), time.Now()
	owner, rules := &fixedOwner{app: ""}, &memRules{}
	e := &Engine{rules: rules, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	e.SetDomainOwners(owner, rules)

	r := Rule{ID: "r1", ResourceID: "domain:a.example.com", Enabled: true, Labels: map[string]string{LabelDomainOwner: "web"}}
	rules.saved = r
	if retired, err := e.retireMovedDomainRule(ctx, r, now); err != nil || retired || !rules.saved.Enabled {
		t.Fatalf("host briefly unassigned must not retire: retired=%v err=%v rule=%+v", retired, err, rules.saved)
	}

	owner.app = "other"
	r = Rule{ID: "r1", ResourceID: "domain:a.example.com", Enabled: true, Labels: map[string]string{LabelDomainOwner: "web", LabelDisabledReason: "moved"}}
	rules.saved = r
	retired, err := e.retireMovedDomainRule(ctx, r, now)
	if err != nil || retired || rules.saved.Labels[LabelDomainOwner] != "other" || rules.saved.Labels[LabelDisabledReason] != "" {
		t.Fatalf("re-enabled rule must adopt the new owner: retired=%v err=%v rule=%+v", retired, err, rules.saved)
	}
}

func TestPausedChannelDoesNotDisableRuleOnSave(t *testing.T) {
	t.Parallel()
	ctx, now := context.Background(), time.Now()
	db := newTestDB(t)
	channel := func(enabled bool) {
		t.Helper()
		ch := NotificationChannel{ID: DefaultAdminEmailChannelID, Name: "Admin email", Kind: NotifyEmail, NotifyURL: "ops@example.com", Enabled: enabled}
		if err := db.SaveNotificationChannel(ctx, ch); err != nil {
			t.Fatal(err)
		}
	}
	stored := func(id string) *Rule {
		t.Helper()
		r, err := db.GetRule(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	channel(false)
	certID := defaultRulePrefix + "cert-test"
	for _, r := range []Rule{
		{ID: "r1", Name: "domain", Kind: KindCertExpiry, ResourceID: "domain:a.example.com", ChannelID: DefaultAdminEmailChannelID, Enabled: true},
		{ID: certID, Name: "cert", Kind: KindCertExpiry, ResourceID: DefaultRuleResource, ChannelID: DefaultAdminEmailChannelID, Enabled: true},
	} {
		if err := db.SaveRule(ctx, r); err != nil {
			t.Fatal(err)
		}
	}

	e := &Engine{rules: db, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	e.SetDomainOwners(&fixedOwner{app: "web"}, db)
	if _, err := e.retireMovedDomainRule(ctx, *stored("r1"), now); err != nil {
		t.Fatal(err)
	}
	if got := stored("r1"); !got.OwnEnabled || got.Labels[LabelDomainOwner] != "web" {
		t.Fatalf("recording the owner changed the rule's own flag: %+v", got)
	}

	if err := db.SetCertExpiryEmail(ctx, "", false); err != nil {
		t.Fatal(err)
	}
	if got := stored(certID); !got.OwnEnabled || got.ChannelID != "" {
		t.Fatalf("turning cert email off changed the rule's own flag: %+v", got)
	}
}

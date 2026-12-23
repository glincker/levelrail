package alerting

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func testActionLinks(on *bool, now *time.Time) *ActionLinks {
	a := NewActionLinks([]byte("k-fake"), "https://lr.example", func(context.Context) bool { return *on },
		func(context.Context) time.Duration { return 10 * time.Minute })
	a.now = func() time.Time { return *now }
	return a
}

func TestActionLinks(t *testing.T) {
	ctx := context.Background()
	on, now := true, time.Unix(1_700_000_000, 0)
	a := testActionLinks(&on, &now)

	tok, err := a.Sign(ctx, ActionLinkRollback, "web", "dep_1")
	if err != nil {
		t.Fatal(err)
	}
	c, err := a.Verify(ctx, tok)
	if err != nil || c.App != "web" || c.Ref != "dep_1" || c.Action != ActionLinkRollback {
		t.Fatalf("verify: %+v %v", c, err)
	}

	payload, sig, _ := strings.Cut(tok, ".")
	other, _ := a.Sign(ctx, ActionLinkRollback, "db", "dep_9")
	otherPayload, _, _ := strings.Cut(other, ".")
	if _, err := a.Verify(ctx, otherPayload+"."+sig); !errors.Is(err, ErrActionLinkInvalid) {
		t.Fatalf("tampered target: %v", err)
	}
	if _, err := a.Verify(ctx, payload+"x."+sig); !errors.Is(err, ErrActionLinkInvalid) {
		t.Fatalf("tampered payload: %v", err)
	}

	if _, err := a.Consume(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Consume(ctx, tok); !errors.Is(err, ErrActionLinkUsed) {
		t.Fatalf("second use: %v", err)
	}

	now = now.Add(11 * time.Minute)
	if _, err := a.Verify(ctx, other); !errors.Is(err, ErrActionLinkExpired) {
		t.Fatalf("expired: %v", err)
	}

	now = now.Add(-11 * time.Minute)
	if !strings.Contains(a.RollbackLine(ctx, "web", "dep_1"), "https://lr.example/action-confirm?t=") {
		t.Fatal("expected a link line")
	}
	on = false
	if a.RollbackLine(ctx, "web", "dep_1") != "" || a.MuteLine(ctx, "web", "r1") != "" {
		t.Fatal("disabled setting must omit links")
	}
	if got := summaryDeployText(DeployOutcome{AppName: "web", Image: "i"}); strings.Contains(got, "action-confirm") {
		t.Fatalf("message carried a link: %s", got)
	}
}

func TestActionLinksChatKindsOnly(t *testing.T) {
	for _, k := range []NotifyKind{NotifySlack, NotifyDiscord, NotifyTelegram, NotifyTeams, NotifyMattermost, NotifyGoogleChat} {
		if !IsChatKind(k) {
			t.Fatalf("%s should be a chat kind", k)
		}
	}
	for _, k := range []NotifyKind{NotifyPagerDuty, NotifyOpsgenie, NotifyNtfy, NotifyEmail, NotifyGeneric, NotifyWebpush} {
		if IsChatKind(k) {
			t.Fatalf("%s must not get action links", k)
		}
	}
}

func TestActionLinksMintedPerCall(t *testing.T) {
	ctx := context.Background()
	on, now := true, time.Unix(1_700_000_000, 0)
	a := testActionLinks(&on, &now)
	first, second := a.MuteLine(ctx, "web", "r1"), a.MuteLine(ctx, "web", "r1")
	if first == second {
		t.Fatal("each channel needs its own single-use link")
	}
}

func TestActionLinksSpentSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	on, now := true, time.Unix(1_700_000_000, 0)
	a := testActionLinks(&on, &now).WithSpentStore(st)
	tok, err := a.Sign(ctx, ActionLinkMute, "web", "rule_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Consume(ctx, tok); err != nil {
		t.Fatalf("first consume: %v", err)
	}
	b := testActionLinks(&on, &now).WithSpentStore(st)
	if _, err := b.Consume(ctx, tok); !errors.Is(err, ErrActionLinkUsed) {
		t.Fatalf("consume after restart: %v", err)
	}
	if _, err := b.Verify(ctx, tok); !errors.Is(err, ErrActionLinkUsed) {
		t.Fatalf("verify after restart: %v", err)
	}
}

type failingSpentStore struct{}

func (failingSpentStore) SpendActionLink(context.Context, string, time.Time, time.Time) (bool, error) {
	return false, errors.New("db busy")
}

func (failingSpentStore) ActionLinkSpent(context.Context, string) (bool, error) {
	return false, errors.New("db busy")
}

func TestActionLinksStoreErrorIsRetryable(t *testing.T) {
	ctx := context.Background()
	on, now := true, time.Unix(1_700_000_000, 0)
	a := testActionLinks(&on, &now).WithSpentStore(failingSpentStore{})
	tok, err := a.Sign(ctx, ActionLinkMute, "web", "rule_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Consume(ctx, tok); !errors.Is(err, ErrActionLinkUnavailable) {
		t.Fatalf("consume: %v", err)
	}
	if _, err := a.Verify(ctx, tok); !errors.Is(err, ErrActionLinkUnavailable) {
		t.Fatalf("verify: %v", err)
	}
}

package plugin

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin/egress"
)

func TestOutputIsCapturedRedactedAndCappedBeforeRemoval(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.installApprovedEnabled("[read]", []string{AbilityRead})
	h.m.cfg.DiagnosticLines = 3
	h.m.Reconcile(ctx)

	const secret = "s3cr3t-token-value"
	rec := h.store.plugins["example"]
	rec.ConfigJSON = `{"webhook_token":"s3cr3t-token-value","room_secret":"room-48151623"}`
	h.store.plugins["example"] = rec
	encoded := base64.StdEncoding.EncodeToString([]byte(secret))
	h.dk.logs = "old line\nauth " + secret + "\nb64 " + encoded + "\nsending to room-48151623\n"
	for _, c := range h.dk.containers {
		c.Running = false
	}
	h.m.Reconcile(ctx)

	if h.dk.count() != 0 {
		t.Fatalf("containers = %d, want the failed one removed", h.dk.count())
	}
	d, err := h.m.Diagnostics(ctx, "example")
	if err != nil {
		t.Fatal(err)
	}
	out := strings.Join(d.Output, "\n")
	if len(d.Output) != 3 || !d.Truncated || d.Failures != 1 || d.NextRetryAt == "" {
		t.Fatalf("diagnostics = %+v", d)
	}
	if strings.Contains(out, secret) || strings.Contains(out, "room-48151623") || strings.Contains(out, encoded) {
		t.Fatalf("output leaks a known value: %q", out)
	}
}

func TestOutputOfARunThatGotACredentialIsWithheld(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.installApprovedEnabled("[read]", []string{AbilityRead})
	h.m.Reconcile(ctx)
	if _, err := h.m.Send(ctx, "example", "s3cr3t-token-value", Notification{ID: "1"}); err != nil {
		t.Fatal(err)
	}
	h.dk.logs = "got s3cr3t-token-value\n"
	for _, c := range h.dk.containers {
		c.Running = false
	}
	h.m.Reconcile(ctx)

	d, err := h.m.Diagnostics(ctx, "example")
	if err != nil || !d.OutputWithheld || len(d.Output) != 0 || d.Failures != 1 || d.LastError == "" || d.NextRetryAt == "" {
		t.Fatalf("diagnostics = %+v, err = %v", d, err)
	}

	// A new container starts clean, so a failed start shows what it printed.
	h.dk.startErr, h.dk.logs = errBoom, "boot failed\n"
	h.advance(time.Minute)
	h.m.Reconcile(ctx)
	d, err = h.m.Diagnostics(ctx, "example")
	if err != nil || d.OutputWithheld || len(d.Output) != 1 || d.Output[0] != "boot failed" {
		t.Fatalf("diagnostics after a failed start = %+v, err = %v", d, err)
	}
}

// slowLogs hands over what it read, but only once the caller's time limit is used up.
type slowLogs struct{ *fakeDocker }

func (d slowLogs) TailLogs(ctx context.Context, name string, n int) (string, error) {
	<-ctx.Done()
	raw, err := d.fakeDocker.TailLogs(ctx, name, n)
	if err != nil {
		return "", err
	}
	return raw, ctx.Err()
}

// ctxStore fails on a dead context, as the real database does.
type ctxStore struct{ *memStore }

func (s ctxStore) GetPlugin(ctx context.Context, name string) (Record, error) {
	if err := ctx.Err(); err != nil {
		return Record{}, err
	}
	return s.memStore.GetPlugin(ctx, name)
}

func (h *harness) failNow(logs string) Diagnostics {
	h.t.Helper()
	ctx := context.Background()
	h.dk.logs = logs
	for _, c := range h.dk.containers {
		c.Running = false
	}
	h.m.Reconcile(ctx)
	d, err := h.m.Diagnostics(ctx, "example")
	if err != nil {
		h.t.Fatal(err)
	}
	return d
}

func (h *harness) setConfig(config string) {
	rec := h.store.plugins["example"]
	rec.ConfigJSON = config
	h.store.plugins["example"] = rec
}

func TestSlowLogReadLeavesNothingInClear(t *testing.T) {
	h := newHarness(t)
	h.installApprovedEnabled("[read]", []string{AbilityRead})
	h.setConfig(`{"api_token":"tok-9f8e7d6c5b"}`)
	h.m.Reconcile(context.Background())
	h.m.docker, h.m.store = slowLogs{h.dk}, ctxStore{h.store}
	h.m.cfg.DiagnosticTimeout = 20 * time.Millisecond

	d := h.failNow("using tok-9f8e7d6c5b\ncut")
	if len(d.Output) != 1 || strings.Contains(d.Output[0], "tok-9f8e7d6c5b") {
		t.Fatalf("diagnostics = %+v, want one redacted line", d)
	}
}

func TestUnreadableSettingsWithholdTheOutput(t *testing.T) {
	h := newHarness(t)
	h.installApprovedEnabled("[read]", []string{AbilityRead})
	h.m.Reconcile(context.Background())
	h.setConfig(`{"api_token":`)
	if d := h.failNow("anything\n"); !d.OutputWithheld || len(d.Output) != 0 {
		t.Fatalf("diagnostics = %+v", d)
	}
}

func TestEveryCallKindWithholdsAfterSendingSettings(t *testing.T) {
	ctx := context.Background()
	schema := `{"properties":{"room":{"type":"string"},"pin":{"type":"string","writeOnly":true}}}`
	notify := func(t *testing.T) *harness {
		h := newHarness(t)
		h.installApprovedEnabled("[read]", []string{AbilityRead})
		return h
	}
	dns := func(t *testing.T) *harness { return dnsHarness(t, []string{AbilityRead}) }
	panel := func(t *testing.T) *harness { return panelHarness(t, []string{AbilityRead}) }
	send := func(h *harness) error {
		_, err := h.m.Send(ctx, "example", "", Notification{ID: "1"})
		return err
	}
	kinds := []struct {
		name  string
		setup func(*testing.T) *harness
		call  func(*harness) error
	}{
		{"send", notify, send},
		{"dns", dns, func(h *harness) error { _, err := h.m.DNSListZones(ctx, "example", ""); return err }},
		{"panel data", panel, func(h *harness) error { _, err := h.m.PanelData(ctx, "example", "deploys", nil); return err }},
		{"panel action", panel, func(h *harness) error {
			_, err := h.m.PanelAction(ctx, "example", "deploys", "refresh", nil)
			return err
		}},
	}
	configs := []struct {
		name, schema, config string
		withheld             bool
	}{
		{"marked by the schema", schema, `{"pin":"9911"}`, true},
		{"looks secret", schema, `{"nested":{"password":"pw-1"}}`, true},
		{"secret in a url", schema, `{"room":["https://chat.example.com/?token=t-1"]}`, true},
		{"no schema", "", `{"room":4815}`, true},
		{"unreadable schema", "{", `{"room":"ops"}`, true},
		{"harmless", schema, `{"room":"ops"}`, false},
	}
	for _, k := range kinds {
		for _, c := range configs {
			t.Run(k.name+"/"+c.name, func(t *testing.T) {
				h := k.setup(t)
				h.m.stopPlugin(ctx, "example")
				h.rpc.describe.ConfigSchema = c.schema
				h.setConfig(c.config)
				h.m.Reconcile(ctx)
				if err := k.call(h); err != nil {
					t.Fatal(err)
				}
				if d := h.failNow("hello\n"); d.OutputWithheld != c.withheld || (len(d.Output) == 0) != c.withheld {
					t.Fatalf("diagnostics = %+v, want withheld %t", d, c.withheld)
				}
			})
		}
	}
}

func TestKeptOutputIsDroppedOnceItIsOld(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.installApprovedEnabled("[read]", []string{AbilityRead})
	h.setConfig(`{"room":"ops-room"}`)
	h.dk.startErr = errBoom
	// A start that fails before any call still shows its output, without the settings.
	d := h.failNow("cannot join ops-room today\n")
	if d.OutputWithheld || len(d.Output) != 1 || strings.Contains(d.Output[0], "ops-room") || !strings.Contains(d.Output[0], "today") || d.CapturedAt == "" {
		t.Fatalf("diagnostics = %+v", d)
	}
	h.setConfig(`{"room":"dev-room"}`)
	if d, err := h.m.Diagnostics(ctx, "example"); err != nil || len(d.Output) != 0 || d.CapturedAt != "" {
		t.Fatalf("after a settings change = %+v, %v", d, err)
	}

	h.advance(time.Hour)
	if d := h.failNow("again\n"); len(d.Output) != 1 {
		t.Fatalf("second failure = %+v", d)
	}
	h.dk.startErr = nil
	h.advance(time.Hour)
	h.m.Reconcile(ctx)
	if d, err := h.m.Diagnostics(ctx, "example"); err != nil || len(d.Output) != 0 || d.CapturedAt != "" {
		t.Fatalf("after a good start = %+v, %v", d, err)
	}
}

func TestProxyTokenPrintedAloneIsHidden(t *testing.T) {
	h := newHarness(t)
	token, hash, err := egress.NewCredential()
	if err != nil {
		t.Fatal(err)
	}
	h.m.egPolicy = map[string]egressEntry{"example": {hash: hash}}
	if got := h.m.withoutProxyToken("example", "x-"+token+" "+token); strings.Contains(got, token) {
		t.Fatalf("token left in %q", got)
	}
}

func TestStartUsesTheRecordReadUnderTheLock(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.installApprovedEnabled("[read]", []string{AbilityRead})
	stale := h.store.plugins["example"]
	fresh := stale
	fresh.OutboundHosts = []string{"hooks.example.com"}
	h.store.plugins["example"] = fresh

	h.m.ensureRunning(ctx, stale)

	if len(h.dk.specs) != 1 || h.dk.specs[0].Network == nil {
		t.Fatalf("specs = %+v, want one start with the new outbound hosts", h.dk.specs)
	}
}

func TestKeyUsesListsSignedPlugins(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.store.keys = []TrustedKey{{KeyID: "ed25519:a", Name: "pub"}}
	h.store.plugins["example"] = Record{Name: "example", KeyID: "ed25519:a", State: StateEnabled}
	h.store.plugins["other"] = Record{Name: "other", KeyID: "ed25519:b", State: StateEnabled}

	uses, err := h.m.KeyUses(ctx, "ed25519:a")
	if err != nil || len(uses.Plugins) != 1 || uses.Plugins[0].Name != "example" || uses.Fingerprint == "" {
		t.Fatalf("uses = %+v, err = %v", uses, err)
	}
	if _, err := h.m.KeyUses(ctx, "ed25519:missing"); err == nil {
		t.Fatal("an unknown key must be refused")
	}
}

func TestStoredProblemsNeverFetches(t *testing.T) {
	f := newMarketFixture(t)
	f.ms.states[BuiltinSourceID] = SourceState{SourceID: BuiltinSourceID, LastError: "boom", ErrorKind: KindFetch}

	failing, updates, err := f.mk.StoredProblems(context.Background())
	if err != nil || len(failing) != 1 || len(updates) != 0 {
		t.Fatalf("failing = %+v updates = %v err = %v", failing, updates, err)
	}
	if f.indexHits != 0 {
		t.Fatalf("the attention feed fetched a source %d times", f.indexHits)
	}
}

func TestOfflineSourceWithAGoodCopyIsNoWarning(t *testing.T) {
	ctx := context.Background()
	f := newMarketFixture(t)
	f.publish(t, 1, f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest))
	problem := func() SourceProblem {
		t.Helper()
		failing, _, err := f.mk.StoredProblems(ctx)
		if err != nil || len(failing) != 1 {
			t.Fatalf("failing = %+v, err = %v", failing, err)
		}
		return failing[0]
	}
	if _, err := f.mk.Refresh(ctx, ""); err != nil {
		t.Fatal(err)
	}
	saved := f.h.now
	f.indexErr = errBoom
	if _, err := f.mk.Refresh(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if p := problem(); !p.SavedAt.Equal(saved) || p.Outdated {
		t.Fatalf("offline with a good copy = %+v", p)
	}
	f.h.advance(8 * 24 * time.Hour)
	if p := problem(); !p.Outdated {
		t.Fatalf("an old copy must be a warning: %+v", p)
	}
	f.h.now = saved
	// The copy is still current, so opening the list settles the failed refresh.
	if _, err := f.mk.Catalog(ctx, false); err != nil {
		t.Fatal(err)
	}
	if failing, _, err := f.mk.StoredProblems(ctx); err != nil || len(failing) != 0 {
		t.Fatalf("after a good load = %+v, err = %v", failing, err)
	}
}

func TestRejectedIndexStaysRejectedUntilAGoodOneArrives(t *testing.T) {
	ctx := context.Background()
	f := newMarketFixture(t)
	f.publish(t, 1, f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest))
	good := f.index
	f.etag = `"good"`
	refresh := func() string {
		t.Helper()
		if _, err := f.mk.Refresh(ctx, ""); err != nil {
			t.Fatal(err)
		}
		return f.ms.states[BuiltinSourceID].ErrorKind
	}
	if kind := refresh(); kind != "" {
		t.Fatalf("good index = %q", kind)
	}
	_, f.rootPriv, _ = ed25519.GenerateKey(rand.Reader)
	f.publish(t, 2)
	f.etag = `"bad"`
	for i := range 2 {
		if kind := refresh(); kind != KindSignature {
			t.Fatalf("check %d of a badly signed index = %q", i, kind)
		}
	}
	// Neither an outage nor the cached copy may hide it.
	f.indexErr = errBoom
	if kind := refresh(); kind != KindSignature {
		t.Fatalf("after an outage = %q", kind)
	}
	if _, err := f.mk.Catalog(ctx, false); err != nil || f.ms.states[BuiltinSourceID].ErrorKind != KindSignature {
		t.Fatalf("after a cached load = %+v, err = %v", f.ms.states[BuiltinSourceID].ErrorKind, err)
	}
	f.indexErr, f.index, f.etag = nil, good, `"good"`
	if kind := refresh(); kind != "" {
		t.Fatalf("good index again = %q", kind)
	}
}

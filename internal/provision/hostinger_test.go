package provision

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/provision/hostingerfake"
)

func newTestHostinger(t *testing.T) (*Hostinger, *hostingerfake.Server) {
	t.Helper()
	f := hostingerfake.New()
	t.Cleanup(f.Close)
	h := NewHostinger(f.URL, f.Token, WithHostingerPoll(time.Millisecond, 50*time.Millisecond))
	// A real tick keeps the bounded-wait case independent of how fast the fake answers.
	h.sleep = func(context.Context, time.Duration) error { time.Sleep(time.Millisecond); return nil }
	return h, f
}

func TestHostingerListAndDescribe(t *testing.T) {
	h, _ := newTestHostinger(t)
	ctx := context.Background()
	list, err := h.ListInstances(ctx, InstanceScope{})
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %v, %v", list, err)
	}
	a := list[0]
	if a.State != InstanceStateRunning || a.PublicIPv4 != "192.0.2.10" || a.PublicIPv6 != "2001:db8::10" || a.OS != "Ubuntu 24.04" || a.MemoryGB != 8 {
		t.Fatalf("row = %+v", a)
	}
	if list[1].State != InstanceStateStopped || list[1].PublicIPv6 != "" {
		t.Fatalf("row2 = %+v", list[1])
	}
	d, err := h.DescribeInstance(ctx, "101")
	if err != nil || d.BootVolumeGB != 100 {
		t.Fatalf("describe = %+v, %v", d, err)
	}
	if _, err := h.DescribeInstance(ctx, "999"); !errors.Is(err, ErrInstanceNotFound) {
		t.Fatalf("missing = %v", err)
	}
	if _, err := h.DescribeInstance(ctx, "../x"); !errors.Is(err, ErrInstanceInvalid) {
		t.Fatalf("bad id = %v", err)
	}
}

func TestHostingerStateFold(t *testing.T) {
	cases := map[string]InstanceState{
		"running": InstanceStateRunning, "starting": InstanceStatePending, "stopping": InstanceStateStopping,
		"stopped": InstanceStateStopped, "destroying": InstanceStateTerminating, "destroyed": InstanceStateTerminated,
		"error": InstanceStateUnknown, "mystery": InstanceStateUnknown,
	}
	for raw, want := range cases {
		if got := (hostingerVMDoc{State: raw}).instance().State; got != want {
			t.Errorf("%s = %s, want %s", raw, got, want)
		}
	}
}

func TestHostingerActionPolling(t *testing.T) {
	h, f := newTestHostinger(t)
	ctx := context.Background()
	f.ActionPolls = 2
	if err := h.InstanceAction(ctx, "102", InstanceActionStart); err != nil {
		t.Fatalf("start: %v", err)
	}
	f.ActionFinal = "error"
	if err := h.InstanceAction(ctx, "102", InstanceActionReboot); !errors.Is(err, ErrInstanceConflict) {
		t.Fatalf("failed action = %v", err)
	}
	f.ActionFinal, f.ActionPolls = "", 1000
	if err := h.InstanceAction(ctx, "101", InstanceActionStop); !errors.Is(err, ErrInstanceConflict) || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("bounded wait = %v", err)
	}
	if err := h.InstanceAction(ctx, "101", InstanceActionSoftStop); !errors.Is(err, ErrInstanceUnsupported) {
		t.Fatalf("soft stop = %v", err)
	}
	f.Mu.Lock()
	f.VMs[0].Locked = true
	f.Mu.Unlock()
	if err := h.InstanceAction(ctx, "101", InstanceActionStart); !errors.Is(err, ErrInstanceConflict) {
		t.Fatalf("locked = %v", err)
	}
}

func TestHostingerUnsupportedVerbs(t *testing.T) {
	h, _ := newTestHostinger(t)
	ctx := context.Background()
	for name, err := range map[string]error{
		"resize":    h.ResizeInstance(ctx, "101", ResizeSpec{}),
		"tags":      h.SetInstanceTags(ctx, "101", nil),
		"terminate": h.TerminateInstance(ctx, "101", false),
	} {
		if !errors.Is(err, ErrInstanceUnsupported) {
			t.Errorf("%s = %v", name, err)
		}
	}
	m := InstanceCapabilities(h)
	if !m.Supports(VerbSSHKeys) || !m.Supports(VerbFirewallSync) || m.Supports(VerbTerminate) || m.SupportsAction(InstanceActionSoftStop) {
		t.Fatalf("matrix = %v", m.Verbs())
	}
}

func TestHostingerEvents(t *testing.T) {
	h, _ := newTestHostinger(t)
	ev, err := h.InstanceEvents(context.Background(), "101", time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(ev) != 1 || ev[0].Kind != "stop" {
		t.Fatalf("events = %v, %v", ev, err)
	}
}

func TestHostingerErrorsNeverEchoToken(t *testing.T) {
	h, f := newTestHostinger(t)
	ctx := context.Background()
	bad := NewHostinger(f.URL, "tok-wrong")
	err := bad.Verify(ctx)
	if !errors.Is(err, ErrInstanceForbidden) || strings.Contains(err.Error(), "tok-wrong") {
		t.Fatalf("bad token = %v", err)
	}
	if err := h.Verify(ctx); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if got := h.redact("x tok-fake y"); strings.Contains(got, "tok-fake") {
		t.Fatalf("redact = %q", got)
	}
}

func TestHostingerRateLimit(t *testing.T) {
	h, f := newTestHostinger(t)
	f.RateLimitNext, f.RetryAfter = 1, "7"
	_, err := h.ListInstances(context.Background(), InstanceScope{})
	var rl *RateLimitError
	if !errors.Is(err, ErrInstanceThrottled) || !errors.As(err, &rl) || rl.RetryAfter != 7*time.Second {
		t.Fatalf("429 = %v (%v)", err, rl)
	}
	var pe *ProviderError
	if !errors.As(err, &pe) || pe.Status != http.StatusTooManyRequests {
		t.Fatalf("status = %v", pe)
	}
}

func TestHostingerKeys(t *testing.T) {
	h, _ := newTestHostinger(t)
	ctx := context.Background()
	key := "ssh-ed25519 AAAAfake levelrail"
	if err := h.AddSSHKey(ctx, "101", key); err != nil {
		t.Fatalf("add: %v", err)
	}
	keys, err := h.ListSSHKeys(ctx, "101")
	if err != nil || len(keys) != 1 || keys[0].Key != key || keys[0].Name != "levelrail" {
		t.Fatalf("list = %v, %v", keys, err)
	}
	if err := h.AddSSHKey(ctx, "101", "a\nb"); !errors.Is(err, ErrInstanceInvalid) {
		t.Fatalf("multiline = %v", err)
	}
	if err := h.RemoveSSHKey(ctx, "101", key); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if keys, _ := h.ListSSHKeys(ctx, "101"); len(keys) != 0 {
		t.Fatalf("after remove = %v", keys)
	}
}

func TestHostingerFirewallSyncTouchesOnlyOwned(t *testing.T) {
	h, f := newTestHostinger(t)
	ctx := context.Background()
	web := FirewallRule{Protocol: "TCP", Port: "443", Source: "any"}
	ops := FirewallRule{Protocol: "TCP", Port: "9000", Source: "203.0.113.0/24"}
	owned, err := h.SyncFirewall(ctx, "7", nil, []FirewallRule{web, ops})
	if err != nil || len(owned) != 2 || owned[0].ID == "" {
		t.Fatalf("first sync = %v, %v", owned, err)
	}
	st, _ := h.FirewallState(ctx, "7")
	if len(st.Rules) != 3 || !st.Synced {
		t.Fatalf("state = %+v", st)
	}
	// Drop ops; the foreign SSH rule and the web rule stay.
	owned, err = h.SyncFirewall(ctx, "7", owned, []FirewallRule{web})
	if err != nil || len(owned) != 1 {
		t.Fatalf("second sync = %v, %v", owned, err)
	}
	st, _ = h.FirewallState(ctx, "7")
	if len(st.Rules) != 2 || st.Rules[0].Protocol != "SSH" {
		t.Fatalf("rules = %+v", st.Rules)
	}
	// A desired rule identical to a foreign one is not claimed.
	owned, err = h.SyncFirewall(ctx, "7", owned, []FirewallRule{web, {Protocol: "SSH", Port: "22", Source: "any"}})
	if err != nil || len(owned) != 1 {
		t.Fatalf("foreign dup = %v, %v", owned, err)
	}
	f.Mu.Lock()
	defer f.Mu.Unlock()
	for _, c := range f.Calls {
		if strings.Contains(c, "activate") || (strings.HasPrefix(c, "PUT") && strings.Contains(c, "rules")) {
			t.Fatalf("forbidden call %s", c)
		}
	}
}

func TestHostingerFirewallSyncKeepsReplacedRuleAndSkipsIdleSync(t *testing.T) {
	h, f := newTestHostinger(t)
	ctx := context.Background()
	web := FirewallRule{Protocol: "TCP", Port: "443", Source: "any"}
	ops := FirewallRule{Protocol: "TCP", Port: "9000", Source: "203.0.113.0/24"}
	owned, err := h.SyncFirewall(ctx, "7", nil, []FirewallRule{web, ops})
	if err != nil || len(owned) != 2 {
		t.Fatalf("first sync = %v, %v", owned, err)
	}
	// Someone replaced the ops rule: the stored id no longer matches, so it is theirs now.
	stale := make([]FirewallRule, len(owned))
	copy(stale, owned)
	for i := range stale {
		if stale[i].Port == "9000" {
			stale[i].ID = "999"
		}
	}
	f.Mu.Lock()
	f.Calls = nil
	f.Mu.Unlock()
	if _, err := h.SyncFirewall(ctx, "7", stale, []FirewallRule{web}); err != nil {
		t.Fatal(err)
	}
	st, _ := h.FirewallState(ctx, "7")
	if len(st.Rules) != 3 {
		t.Fatalf("a rule with a different id must not be deleted: %+v", st.Rules)
	}
	f.Mu.Lock()
	defer f.Mu.Unlock()
	for _, c := range f.Calls {
		if strings.HasPrefix(c, "DELETE") || strings.HasSuffix(c, "/sync") {
			t.Fatalf("an idle sync must change nothing, saw %s", c)
		}
	}
}

package link

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/store"
)

// fakeRole follows the supervisor's rule: it runs only while enabled, needed and backed.
type fakeRole struct {
	enabled, needed bool
	backend         Backend
	restarts        int
	broken          string
	lc              fakeCore
}

func (r *fakeRole) SetEnabled(on bool) { r.enabled = on }
func (r *fakeRole) SetNeeded(n bool)   { r.needed = n }
func (r *fakeRole) SetBackend(b Backend) {
	r.backend = b
	r.restarts++
}

func (r *fakeRole) Health() (bool, string) { return r.enabled && r.broken == "", r.broken }
func (r *fakeRole) running() bool {
	return r.enabled && r.needed && r.backend != nil && r.broken == ""
}

func (r *fakeRole) Core() (api.LinkCore, error) {
	if !r.running() {
		return nil, &api.LinkError{Code: api.LinkCodeUnavailable}
	}
	return &r.lc, nil
}

type fakeCore struct {
	api.LinkCore
	confirmed, reasons []string
	closeErr           error
}

func (f *fakeCore) CreateInvitation(context.Context, api.LinkInviteRequest) (api.LinkInvitation, error) {
	return api.LinkInvitation{Invitation: "code"}, nil
}

func (f *fakeCore) ConfirmPairing(_ context.Context, _, hash string) (bool, error) {
	f.confirmed = append(f.confirmed, hash)
	return true, nil
}

func (f *fakeCore) CloseLink(_ context.Context, _, reason string) error {
	f.reasons = append(f.reasons, reason)
	return f.closeErr
}

type wired struct {
	*env
	conn *Connector
	role *fakeRole
	on   bool
	err  error
}

func newWired(t *testing.T) *wired {
	w := &wired{env: newEnv(t), role: &fakeRole{}, on: true}
	w.conn = &Connector{Service: w.Service, Role: w.role, Enabled: func(context.Context) (bool, error) { return w.on, w.err }}
	w.conn.Attach()
	return w
}

// pair links through the connector the way the link process does it.
func (w *wired) pair(key string, grants ...store.LinkGrant) string {
	w.t.Helper()
	ctx := context.Background()
	l, _, err := w.Invite(ctx, admin, "nas", "")
	w.must(err)
	hash := strings.Repeat(key, 64)
	w.must(w.conn.ReportEvent(ctx, l.ID, api.LinkEvent{Kind: api.LinkEventPairingReady, Pairing: &api.LinkPairing{Phrase: "alpha bravo", PeerKeyHash: hash}}))
	got, err := w.Confirm(ctx, admin, l.ID, grants)
	w.must(err)
	if n := len(w.role.lc.confirmed); got.State != store.LinkActive || w.role.lc.confirmed[n-1] != hash {
		w.t.Fatalf("state %q, confirmed %v", got.State, w.role.lc.confirmed)
	}
	return l.ID
}

func TestLinkingRunsOnlyWhenEnabled(t *testing.T) {
	w := newWired(t)
	ctx := context.Background()
	w.on = false
	w.must(w.conn.Tick(ctx))
	if _, _, err := w.Invite(ctx, admin, "nas", ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("invite while off: %v", err)
	}
	w.on = true
	w.must(w.conn.Tick(ctx))
	if !w.role.enabled || w.role.running() {
		t.Fatal("the process runs without any link")
	}
	id := w.pair("a")
	for name, off := range map[string]func(){"switch": func() { w.on = false }, "unreadable setting": func() { w.err = errors.New("disk") }} {
		w.on, w.err = true, nil
		w.must(w.conn.Tick(ctx))
		if !w.role.running() {
			t.Fatal("the process must run for an active link")
		}
		off()
		_ = w.conn.Tick(ctx)
		if w.role.enabled || w.role.needed {
			t.Fatalf("%s: the process still runs", name)
		}
	}
	w.must(w.Revoke(ctx, admin, id))
	w.on, w.err = true, nil
	w.must(w.conn.Tick(ctx))
	if w.role.needed {
		t.Fatal("a revoked link keeps the process running")
	}
	w.role.broken = "not isolated"
	if a := w.conn.Availability(ctx); a.Available || !strings.Contains(a.Reason, "isolated") {
		t.Fatalf("availability = %+v", a)
	}
}

func TestOnlyRevocationTellsThePeer(t *testing.T) {
	w := newWired(t)
	ctx := context.Background()
	id := w.pair("a")
	w.must(w.Suspend(ctx, admin, id, "pause"))
	before := w.role.restarts
	w.must(w.Resume(ctx, admin, id))
	if w.role.restarts == before {
		t.Fatal("a resumed link was not loaded again")
	}
	w.must(w.Revoke(ctx, admin, id))
	other := w.pair("b")
	w.must(w.conn.ReportEvent(ctx, other, api.LinkEvent{Kind: api.LinkEventPeerClosed}))
	if l, err := w.DB.GetLink(ctx, other); err != nil || l.State != store.LinkRevoked {
		t.Fatalf("link the peer ended = %+v, %v", l, err)
	}
	var told []bool
	for _, r := range w.role.lc.reasons {
		told = append(told, strings.HasPrefix(r, "revoked"))
	}
	if len(told) != 3 || told[0] || !told[1] || told[2] {
		t.Fatalf("reasons = %q, only our own revoke may start with revoked", w.role.lc.reasons)
	}
	// A process that cannot confirm the close must be replaced.
	w.role.lc.closeErr = errors.New("stuck")
	id = w.pair("c")
	before = w.role.restarts
	w.must(w.Revoke(ctx, admin, id))
	if w.role.restarts == before {
		t.Fatal("a stuck process kept a revoked link")
	}
}

// A peer that was away when the link was revoked is told later, and the keys go once it knows or time runs out.
func TestRevokeOfAnAbsentPeerIsFinishedLater(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		suspended bool
		finish    func(*wired, string) error
		action    string
	}{
		"told later": {false, func(w *wired, id string) error {
			return w.conn.ReportEvent(ctx, id, api.LinkEvent{Kind: api.LinkEventPeerNotified})
		}, AuditPeerNotified},
		"suspended before": {true, func(w *wired, id string) error {
			return w.conn.ReportEvent(ctx, id, api.LinkEvent{Kind: api.LinkEventPeerNotified})
		}, AuditPeerNotified},
		"both sides revoked": {false, func(w *wired, id string) error {
			return w.conn.ReportEvent(ctx, id, api.LinkEvent{Kind: api.LinkEventPeerClosed})
		}, AuditPeerNotified},
		"never came back, linking off": {false, func(w *wired, _ string) error {
			w.on, w.now = false, w.now.Add(w.Limits.RevokeNoticeTTL)
			return w.conn.Tick(ctx)
		}, AuditNoticeExpired},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWired(t)
			id := w.pair("a", store.LinkGrant{Kind: store.LinkGrantStatus, Target: "proj_a"})
			w.must(w.SaveState(ctx, id, 0, []byte("link key")))
			if tc.suspended {
				w.must(w.Suspend(ctx, admin, id, "pause"))
			}
			before := w.role.restarts
			w.must(w.Revoke(ctx, admin, id))
			if tc.suspended && w.role.restarts == before {
				t.Fatal("the process forgot the suspended link and was not started again")
			}
			w.refused(w.request(id, "after", store.LinkGrantStatus), ReasonNotActive)
			w.must(w.conn.Tick(ctx))
			start, err := w.conn.LinkStart(ctx)
			w.must(err)
			if !w.role.needed || len(start.Links) != 1 || start.Links[0].Phase != api.LinkPhaseRevoked {
				t.Fatalf("needed %v, start %+v", w.role.needed, start.Links)
			}
			w.must(w.Revoke(ctx, admin, id)) // repeating it must not drop the notice
			if waiting, err := w.NoticePending(ctx, id); err != nil || !waiting {
				t.Fatalf("notice pending = %v, %v", waiting, err)
			}
			w.must(tc.finish(w, id))
			w.must(tc.finish(w, id))
			if _, err := w.DB.GetSecretValue(ctx, store.LinkSecretsKey(id), store.LinkStateKey); !errors.Is(err, store.ErrSecretValueNotFound) {
				t.Fatalf("keys are still stored: %v", err)
			}
			w.must(w.conn.Tick(ctx))
			if w.role.needed || w.actions(tc.action) != 1 {
				t.Fatalf("needed %v, audit rows %d", w.role.needed, w.actions(tc.action))
			}
		})
	}
}

func TestConnectionStateFollowsThePeer(t *testing.T) {
	w := newWired(t)
	ctx := context.Background()
	id := w.pair("a")
	report := func(kind, detail string) {
		w.must(w.conn.ReportEvent(ctx, id, api.LinkEvent{Kind: kind, Detail: detail}))
	}
	report(api.LinkEventConnected, "")
	up := w.now.UTC()
	w.now = w.now.Add(time.Minute)
	report(api.LinkEventRequestRefused, "wrong key")
	if c := w.conn.Connection(id); !c.Connected || !c.Since.Equal(up) || c.Detail != "wrong key" {
		t.Fatalf("a refused stranger changed the live connection: %+v", c)
	}
	if l, err := w.DB.GetLink(ctx, id); err != nil || !l.LastSeenAt.Equal(up) {
		t.Fatalf("last seen %v, %v", l.LastSeenAt, err)
	}
	report(api.LinkEventDisconnected, "gone")
	if c := w.conn.Connection(id); c.Connected || !c.Since.Equal(w.now) {
		t.Fatalf("connection = %+v", c)
	}
	report(api.LinkEventConnected, "")
	_, err := w.conn.LinkStart(ctx)
	w.must(err)
	if w.conn.Connection(id).Connected {
		t.Fatal("a new process inherited the old session")
	}
	w.must(w.Suspend(ctx, admin, id, "pause"))
	report(api.LinkEventConnected, "")
	if w.conn.Connection(id).Connected {
		t.Fatal("a suspended link shows a connection")
	}
}

func TestStatusIsRefusedWhenAccessEndsWhileReading(t *testing.T) {
	w := newWired(t)
	ctx := context.Background()
	id := w.pair("a", store.LinkGrant{Kind: store.LinkGrantStatus, Target: "proj_a"}, store.LinkGrant{Kind: store.LinkGrantStatus, Target: "proj_b"})
	w.conn.Status = func(context.Context, []string) (api.LinkStatus, error) {
		return api.LinkStatus{}, w.SetGrants(ctx, admin, id, []store.LinkGrant{{Kind: store.LinkGrantStatus, Target: "proj_a"}})
	}
	var le *api.LinkError
	if _, err := w.conn.ReadStatus(ctx, id); !errors.As(err, &le) || le.Code != api.LinkCodeRefused {
		t.Fatalf("status = %v, want refused", err)
	}
	if n := w.actions(AuditRefused); n != 1 {
		t.Fatalf("refusal audit rows = %d, want 1", n)
	}
}

func TestPeerStateChangesAreAudited(t *testing.T) {
	w := newWired(t)
	id := w.pair("a")
	for _, kind := range []string{
		api.LinkEventConnected, api.LinkEventConnected, api.LinkEventRequestRefused, api.LinkEventRequestRefused, api.LinkEventDisconnected,
	} {
		w.must(w.conn.ReportEvent(context.Background(), id, api.LinkEvent{Kind: kind}))
	}
	for _, action := range []string{AuditConnected, AuditRefused, AuditDisconnected} {
		if n := w.actions(action); n != 1 {
			t.Fatalf("%s rows = %d, want 1", action, n)
		}
	}
	lim := LoadLimits(func(string) string { return "9000h" })
	if lim.RevokeNoticeTTL != maxRevokeNoticeTTL {
		t.Fatalf("revoke notice ttl = %s, want the cap", lim.RevokeNoticeTTL)
	}
}

func TestDeployIsRecheckedBeforeExecution(t *testing.T) {
	w := newWired(t)
	ctx := context.Background()
	statusOnly := w.pair("b")
	deploy := []store.LinkGrant{{Kind: store.LinkGrantDeployExisting, Target: "web"}}
	if err := w.SetGrants(ctx, admin, statusOnly, deploy); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("deploy grant without an executor: %v", err)
	}
	if _, err := w.Confirm(ctx, admin, statusOnly, deploy); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("confirm with a deploy grant without an executor: %v", err)
	}
	// A grant stored while deploys were served must still be refused once they are not.
	w.conn.Deploy = func(context.Context, api.LinkDeploy, Decision, func(context.Context) error) (string, error) {
		return "", nil
	}
	id := w.pair("a", store.LinkGrant{Kind: store.LinkGrantDeployExisting, Target: "web", Mode: store.LinkModeAuto},
		store.LinkGrant{Kind: store.LinkGrantDeployExisting, Target: "api"})
	w.conn.Deploy = nil
	req := func(n, app string) api.LinkDeploy {
		return api.LinkDeploy{LinkID: id, DeployID: "deploy-" + n + "-0000000000", App: app, GitRef: "main", ExpiresAtUnix: w.now.Add(time.Minute).Unix()}
	}
	var le *api.LinkError
	if _, err := w.conn.RequestDeploy(ctx, req("none", "web")); !errors.As(err, &le) || le.Code != api.LinkCodeUnavailable {
		t.Fatalf("deploy without an executor: %v", err)
	}
	if _, err := w.conn.ReadStatus(ctx, id); !errors.As(err, &le) || le.Code != api.LinkCodeUnavailable {
		t.Fatalf("status without a source: %v", err)
	}
	ran := 0
	w.conn.Deploy = func(ctx context.Context, _ api.LinkDeploy, _ Decision, recheck func(context.Context) error) (string, error) {
		// Suspended while the work waited in a queue.
		if ran++; ran == 2 {
			w.must(w.Suspend(ctx, admin, id, "pause"))
		}
		return "att1", recheck(ctx)
	}
	for _, tc := range []struct{ id, app, outcome, reason string }{
		{"ask", "api", api.LinkDeployRefused, reasonApproval},
		{"other", "db", api.LinkDeployRefused, string(ReasonNotAvailable)},
		{"ok", "web", api.LinkDeployAccepted, ""},
		{"ok", "web", api.LinkDeployRefused, string(ReasonRepeated)},
		{"queued", "web", api.LinkDeployRefused, string(ReasonNotActive)},
	} {
		got, err := w.conn.RequestDeploy(ctx, req(tc.id, tc.app))
		if err != nil || got.Outcome != tc.outcome || got.Reason != tc.reason {
			t.Fatalf("%s %s = %+v, %v", tc.id, tc.app, got, err)
		}
	}
	if ran != 2 {
		t.Fatalf("executor ran %d times, want 2", ran)
	}
}

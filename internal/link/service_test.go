package link

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type fakeEngine struct {
	confirmErr error
	confirmed  []string
	closed     []string
}

func (e *fakeEngine) Availability(context.Context) Availability { return Availability{Available: true} }
func (e *fakeEngine) CreateInvitation(context.Context, InvitationRequest) (string, error) {
	return "one-time-code", nil
}
func (e *fakeEngine) AcceptInvitation(context.Context, string, string) (Pairing, error) {
	return Pairing{PeerName: "peer", PeerKeyHash: strings.Repeat("d", 64)}, nil
}
func (e *fakeEngine) ConfirmPairing(_ context.Context, _, hash string) (bool, error) {
	e.confirmed = append(e.confirmed, hash)
	return false, e.confirmErr
}
func (e *fakeEngine) OpenLink(context.Context, string) error { return nil }
func (e *fakeEngine) CloseLink(_ context.Context, id, _ string) error {
	e.closed = append(e.closed, id)
	return errors.New("engine is stuck")
}

type env struct {
	*Service
	t   *testing.T
	eng *fakeEngine
	now time.Time
}

var admin = Actor{Type: "session", ID: "u1", Name: "root"}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "cp.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"proj_a", "proj_b"} {
		if err := db.SaveProject(ctx, store.Project{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, app := range []string{"web", "api"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "nginx:1"}); err != nil {
			t.Fatal(err)
		}
	}
	e := &env{t: t, eng: &fakeEngine{}, now: time.Unix(1_800_000_000, 0)}
	e.Service = &Service{DB: db, Sealer: secrets.NewManager(db, mk), Engine: e.eng, Limits: LoadLimits(func(string) string { return "" }), Now: func() time.Time { return e.now }}
	return e
}

func (e *env) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) active(key string, grants ...store.LinkGrant) string {
	e.t.Helper()
	ctx := context.Background()
	l, _, err := e.Invite(ctx, admin, "nas", "")
	e.must(err)
	e.must(e.PeerProved(ctx, l.ID, "peer", strings.Repeat(key, 64)))
	e.must(e.PeerConfirmed(ctx, l.ID))
	got, err := e.Confirm(ctx, admin, l.ID, grants)
	e.must(err)
	if got.State != store.LinkActive {
		e.t.Fatalf("state = %q, want active", got.State)
	}
	return l.ID
}

func (e *env) request(link, id, kind string) Request {
	return Request{LinkID: link, RequestID: "request-" + id + "-0000000000", ExpiresAt: e.now.Add(time.Minute), Kind: kind}
}

func (e *env) refused(r Request, want Reason) {
	e.t.Helper()
	d, err := e.Authorize(context.Background(), r)
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Reason != want {
		e.t.Fatalf("decision = %+v, err = %v, want refusal %q", d, err, want)
	}
}

func (e *env) actions(action string) int {
	e.t.Helper()
	rows, err := e.DB.ListAuditEntries(context.Background(), 500, nil, store.AuditEntryFilter{Action: action})
	e.must(err)
	return len(rows)
}

func TestAuthorizeGrants(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	empty := e.active("a")
	d, err := e.Authorize(ctx, e.request(empty, "none", store.LinkGrantStatus))
	e.must(err)
	if len(d.Projects) != 0 {
		t.Fatalf("a link without grants sees %v", d.Projects)
	}
	id := e.active("b", store.LinkGrant{Kind: store.LinkGrantStatus, Target: "proj_a"}, store.LinkGrant{Kind: store.LinkGrantDeployExisting, Target: "web"})
	d, err = e.Authorize(ctx, e.request(id, "all", store.LinkGrantStatus))
	e.must(err)
	if len(d.Projects) != 1 || d.Projects[0] != "proj_a" {
		t.Fatalf("projects = %v, want only proj_a", d.Projects)
	}
	r := e.request(id, "deploy", store.LinkGrantDeployExisting)
	r.App = "web"
	d, err = e.Authorize(ctx, r)
	e.must(err)
	if !d.NeedsApproval {
		t.Fatal("a deploy grant must ask by default")
	}
	e.refused(r, ReasonRepeated)
	e.must(e.Recheck(ctx, id, d))
	if e.actions(AuditNeedsApproval) != 1 || e.actions(AuditDeploy) != 0 || e.actions(AuditRefused) != 1 {
		t.Fatal("a pending deploy and a refusal must each leave one audit row")
	}

	for name, mut := range map[string]func(*Decision){
		"other life": func(d *Decision) { d.Incarnation = "old" },
		"now asks":   func(d *Decision) { d.NeedsApproval = false },
	} {
		stale := d
		mut(&stale)
		var ref *Refusal
		if err := e.Recheck(ctx, id, stale); !errors.As(err, &ref) || ref.Reason != ReasonNotAvailable {
			t.Fatalf("%s: recheck = %v", name, err)
		}
	}

	for name, tc := range map[string]struct {
		mut  func(*Request)
		want Reason
	}{
		"unselected project": {func(r *Request) { r.Project = "proj_b" }, ReasonNotAvailable},
		"missing project":    {func(r *Request) { r.Project = "proj_x" }, ReasonNotAvailable},
		"unselected app":     {func(r *Request) { r.Kind, r.App = store.LinkGrantDeployExisting, "api" }, ReasonNotAvailable},
		"missing app":        {func(r *Request) { r.Kind, r.App = store.LinkGrantDeployExisting, "nope" }, ReasonNotAvailable},
		"no app":             {func(r *Request) { r.Kind = store.LinkGrantDeployExisting }, ReasonNotAvailable},
		"other link":         {func(r *Request) { r.LinkID, r.Project = empty, "proj_a" }, ReasonNotAvailable},
		"unknown link":       {func(r *Request) { r.LinkID = "lnk_x" }, ReasonUnknownLink},
		"unknown kind":       {func(r *Request) { r.Kind = "exec" }, ReasonInvalid},
		"short request id":   {func(r *Request) { r.RequestID = "x" }, ReasonInvalid},
		"expired":            {func(r *Request) { r.ExpiresAt = e.now }, ReasonExpired},
		"expiry too far":     {func(r *Request) { r.ExpiresAt = e.now.Add(time.Hour) }, ReasonExpired},
	} {
		t.Run(name, func(t *testing.T) {
			e.t = t
			r := e.request(id, "table", store.LinkGrantStatus)
			tc.mut(&r)
			e.refused(r, tc.want)
		})
	}
	e.t = t

	// A new app with the same name must not inherit the grant.
	e.must(e.DB.DeleteDesiredService(ctx, "web"))
	e.must(e.DB.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}))
	r = e.request(id, "reborn", store.LinkGrantDeployExisting)
	r.App = "web"
	e.refused(r, ReasonNotAvailable)
	if err := e.Recheck(ctx, id, d); err == nil {
		t.Fatal("a decision for the old app passed the recheck")
	}
}

func TestAuthorizeRateLimitKeepsAuditSmall(t *testing.T) {
	e := newEnv(t)
	e.Limits.RequestsPerMinute = 2
	id := e.active("a")
	for range 2 {
		e.refused(Request{LinkID: id}, ReasonInvalid)
	}
	for range 5 {
		e.refused(Request{LinkID: id}, ReasonTooMany)
	}
	if n := e.actions(AuditRefused); n != 3 {
		t.Fatalf("audit rows = %d, want 3", n)
	}
	e.now = e.now.Add(time.Minute)
	_, err := e.Authorize(context.Background(), e.request(id, "later", store.LinkGrantStatus))
	e.must(err)
}

func TestRevokeWithoutEngine(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	id := e.active("a", store.LinkGrant{Kind: store.LinkGrantStatus, Target: "proj_a"})
	e.must(e.SaveState(ctx, id, 0, []byte("link key")))
	states, err := e.EngineStates(ctx)
	e.must(err)
	if len(states) != 1 || string(states[0].Blob) != "link key" || states[0].Version != 1 {
		t.Fatalf("states = %+v", states)
	}
	if err := e.SaveState(ctx, id, 0, []byte("stale")); !errors.Is(err, store.ErrLinkBlobConflict) {
		t.Fatalf("stale save: %v", err)
	}
	raw, err := e.DB.GetSecretValue(ctx, store.LinkSecretsKey(id), store.LinkStateKey)
	e.must(err)
	if strings.Contains(string(raw), "link key") {
		t.Fatal("state is stored in plain text")
	}

	e.Engine = nil
	e.must(e.Revoke(ctx, admin, id))
	e.refused(e.request(id, "after", store.LinkGrantStatus), ReasonNotActive)
	if _, err := e.DB.GetSecretValue(ctx, store.LinkSecretsKey(id), store.LinkStateKey); !errors.Is(err, store.ErrSecretValueNotFound) {
		t.Fatalf("key state survived the revoke: %v", err)
	}
	if err := e.SaveState(ctx, id, 1, []byte("late")); !errors.Is(err, store.ErrLinkState) {
		t.Fatalf("late save: %v", err)
	}
	e.Engine = e.eng
	if err := e.Resume(ctx, admin, id); !errors.Is(err, store.ErrLinkState) {
		t.Fatalf("resume after revoke: %v", err)
	}
	l, _, err := e.Invite(ctx, admin, "again", "")
	e.must(err)
	if err := e.PeerProved(ctx, l.ID, "peer", strings.Repeat("a", 64)); !errors.Is(err, store.ErrLinkPeerKeyUsed) {
		t.Fatalf("reused peer key: %v", err)
	}
}

func TestPairingNeedsBothSides(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	l, code, err := e.Invite(ctx, admin, "nas", "")
	e.must(err)
	if _, err := e.Confirm(ctx, admin, l.ID, nil); !errors.Is(err, store.ErrLinkState) {
		t.Fatalf("confirm before the peer proved itself: %v", err)
	}
	e.must(e.PeerProved(ctx, l.ID, "peer", strings.Repeat("a", 64)))
	if err := e.PeerProved(ctx, l.ID, "other", strings.Repeat("b", 64)); !errors.Is(err, store.ErrLinkState) {
		t.Fatalf("second peer: %v", err)
	}
	got, err := e.Confirm(ctx, admin, l.ID, nil)
	e.must(err)
	if hash := strings.Repeat("a", 64); len(e.eng.confirmed) != 1 || e.eng.confirmed[0] != hash {
		t.Fatalf("engine was asked to confirm %v, want the key the admin saw", e.eng.confirmed)
	}
	if got.State != store.LinkPending {
		t.Fatalf("state = %q after one confirmation", got.State)
	}
	e.refused(e.request(l.ID, "early", store.LinkGrantStatus), ReasonNotActive)
	e.now = e.now.Add(e.Limits.InviteTTL)
	if err := e.PeerConfirmed(ctx, l.ID); !errors.Is(err, store.ErrLinkPairingExpired) {
		t.Fatalf("late confirmation: %v", err)
	}
	e.must(e.ExpirePairings(ctx))
	if _, err := e.DB.GetLink(ctx, l.ID); !errors.Is(err, store.ErrLinkNotFound) {
		t.Fatalf("expired pairing is still stored: %v", err)
	}
	rows, err := e.DB.ListAuditEntries(ctx, 100, nil, store.AuditEntryFilter{})
	e.must(err)
	for _, r := range rows {
		if strings.Contains(r.Detail, code) {
			t.Fatal("the invitation code reached the audit log")
		}
	}

	// If the engine cannot confirm, the link must not stay active on one side.
	l, _, err = e.Invite(ctx, admin, "nas", "")
	e.must(err)
	e.must(e.PeerProved(ctx, l.ID, "peer", strings.Repeat("c", 64)))
	e.must(e.PeerConfirmed(ctx, l.ID))
	e.eng.confirmErr = errors.New("gone")
	if _, err := e.Confirm(ctx, admin, l.ID, nil); err == nil {
		t.Fatal("confirm succeeded without the engine")
	}
	got, err = e.DB.GetLink(ctx, l.ID)
	e.must(err)
	if got.State != store.LinkRevoked {
		t.Fatalf("state = %q, want revoked", got.State)
	}
}

func TestLockAndMissingEngineOnlyAllowLess(t *testing.T) {
	ctx := context.Background()
	status := store.LinkGrant{Kind: store.LinkGrantStatus, Target: "proj_a"}
	auto := store.LinkGrant{Kind: store.LinkGrantDeployExisting, Target: "web", Mode: store.LinkModeAuto}
	ask := store.LinkGrant{Kind: store.LinkGrantDeployExisting, Target: "web"}
	for name, tc := range map[string]struct {
		block func(*env)
		want  error
	}{
		"emergency lock": {func(e *env) { e.must(e.DB.SetEmergencyLock(ctx, "root", "incident", e.now)) }, store.ErrLinkEmergencyLocked},
		"no engine":      {func(e *env) { e.Engine = Unavailable{} }, store.ErrLinkWiden},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			id := e.active("a", status, auto)
			tc.block(e)
			e.must(e.SetGrants(ctx, admin, id, []store.LinkGrant{ask}))
			for _, wider := range [][]store.LinkGrant{{auto}, {ask, status}} {
				if err := e.SetGrants(ctx, admin, id, wider); !errors.Is(err, tc.want) {
					t.Fatalf("widen: %v, want %v", err, tc.want)
				}
			}
			if _, _, err := e.Invite(ctx, admin, "new", ""); err == nil {
				t.Fatal("a new pairing started")
			}
			if errors.Is(tc.want, store.ErrLinkEmergencyLocked) {
				e.refused(e.request(id, "locked", store.LinkGrantStatus), ReasonLocked)
			}
			e.must(e.Revoke(ctx, admin, id))
		})
	}
}

func TestRestoreMarksSuspendedLinks(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cp.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	now := time.Unix(1_800_000_000, 0)
	audit := func(id string) store.AuditEntry {
		return store.AuditEntry{ID: id, CreatedAt: store.FormatAuditTime(now)}
	}
	if err := db.CreateLink(ctx, store.Link{ID: "lnk_1", Name: "nas", Role: "listen", CreatedAt: now}, audit("a1")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE links SET state = 'suspended', state_reason = 'paused'`); err != nil {
		t.Fatal(err)
	}
	n, err := store.SuspendRestoredLinks(ctx, path)
	if err != nil || n != 1 {
		t.Fatalf("marked %d, %v, want 1", n, err)
	}
	l, err := db.GetLink(ctx, "lnk_1")
	if err != nil || l.StateReason != store.LinkReasonRestored {
		t.Fatalf("link = %+v, %v", l, err)
	}
}

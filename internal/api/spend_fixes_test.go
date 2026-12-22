package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
	"google.golang.org/grpc/codes"
)

// tagFake adds the optional tag lookup of a plugin provisioner to the shared fake.
type tagFake struct {
	fakeNodeProvisioner
	refs   []plugin.ServerRef
	tagErr error
}

func (f *tagFake) ListServersByTag(context.Context, string) ([]plugin.ServerRef, error) {
	return f.refs, f.tagErr
}

// datedSecrets adds the key times of the real secrets manager to the shared fake.
type datedSecrets struct {
	*fakeNodeProviderSecrets
	updatedAt time.Time
	listErr   error
}

func (s *datedSecrets) ListKeys(context.Context, string) ([]store.SecretKeyInfo, error) {
	return []store.SecretKeyInfo{{Key: store.NodeProviderTokenEnvKey, UpdatedAt: s.updatedAt}}, s.listErr
}

func tagFixture(t *testing.T, fake NodeProvisioner) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	// Older than every heldRow, so the credential counts as unchanged.
	secrets := &datedSecrets{fakeNodeProviderSecrets: newFakeNodeProviderSecrets(), updatedAt: time.Now().Add(-24 * time.Hour)}
	_ = secrets.SetValue(context.Background(), store.NodeProviderSecretsKey("hetzner"), store.NodeProviderTokenEnvKey, "tok")
	rt, db := newTestRouterWithNodeProvisioningAny(t, secrets, fake)
	return rt, db, loginTestSession(t, rt, db)
}

func unknownRow(id string) store.NodeProvision {
	p := heldRow(id, "hetzner", "", "u1", 5*spendMicros)
	p.Status, p.FailureReason = store.NodeProvisionStatusFailed, "timeout"+store.NodeProvisionOutcomeUnknownNote
	p.UpdatedAt = p.CreatedAt
	return p
}

// saveUnknown keeps the row's UpdatedAt, which saveProv overwrites with now.
func saveUnknown(t *testing.T, db *store.DB, p store.NodeProvision) {
	t.Helper()
	p.Role = "general"
	if err := db.SaveNodeProvision(context.Background(), p); err != nil {
		t.Fatal(err)
	}
}

func getProv(t *testing.T, db *store.DB, id string) store.NodeProvision {
	t.Helper()
	p, err := db.GetNodeProvision(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStaleSweepKeepsCountingUnrecordedCreate(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	p := heldRow("stuck", "hetzner", "", "u1", 5*spendMicros)
	p.Status, p.CreatedAt = store.NodeProvisionStatusCreating, time.Now().Add(-48*time.Hour)
	saveProv(t, db, p)
	rows, _ := db.ListNodeProvisions(context.Background())
	rt.reconcileStaleNodeProvisions(context.Background(), rows)
	got := getProv(t, db, "stuck")
	if got.Status != store.NodeProvisionStatusFailed || !got.ReleasedAt.IsZero() || !spendHeld(got) {
		t.Fatalf("a stuck create may have a server, it must keep counting: %+v", got)
	}
}

func TestCreateOutcomeUnknownPluginCodes(t *testing.T) {
	for _, c := range []codes.Code{codes.InvalidArgument, codes.Unauthenticated, codes.PermissionDenied} {
		if createOutcomeUnknown(&plugin.CloudCallError{Op: "create", Plugin: "x", Code: c}) {
			t.Errorf("code %v is a definite refusal", c)
		}
	}
	for _, c := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.Internal, codes.Unknown} {
		if !createOutcomeUnknown(&plugin.CloudCallError{Op: "create", Plugin: "x", Code: c}) {
			t.Errorf("code %v leaves the outcome unknown", c)
		}
	}
}

func confirmGone(rt *Router, cookie *http.Cookie, t *testing.T, id string) (int, string) {
	rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/"+id+"/confirm-gone", "")
	return rec.Code, rec.Body.String()
}

func TestConfirmGoneOutcomes(t *testing.T) {
	t.Run("provider reports no server destroys and releases", func(t *testing.T) {
		rt, db, cookie := tagFixture(t, &tagFake{})
		saveUnknown(t, db, unknownRow("u"))
		if code, body := confirmGone(rt, cookie, t, "u"); code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
		got := getProv(t, db, "u")
		if got.Status != store.NodeProvisionStatusDestroyed || got.ReleasedAt.IsZero() || spendHeld(got) {
			t.Fatalf("row = %+v", got)
		}
		audit, _ := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
		found := false
		for _, e := range audit {
			if e.Action == AuditActionNodeProvisionConfirmGone {
				found = true
				if strings.Contains(e.Detail, "tok") || !strings.Contains(e.Detail, `"outcome":"gone"`) {
					t.Fatalf("audit detail = %s", e.Detail)
				}
			}
		}
		if !found {
			t.Fatal("confirm-gone must be audited")
		}
	})
	t.Run("live server is adopted and keeps counting", func(t *testing.T) {
		rt, db, cookie := tagFixture(t, &tagFake{refs: []plugin.ServerRef{{ID: "srv-9"}}})
		saveUnknown(t, db, unknownRow("l"))
		if code, body := confirmGone(rt, cookie, t, "l"); code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
		got := getProv(t, db, "l")
		if got.ProviderServerID != "srv-9" || !got.ReleasedAt.IsZero() || !spendHeld(got) {
			t.Fatalf("row = %+v", got)
		}
	})
	t.Run("provider unable changes nothing", func(t *testing.T) {
		rt, db, cookie := tagFixture(t, &tagFake{tagErr: errors.New("down")})
		saveUnknown(t, db, unknownRow("n"))
		code, _ := confirmGone(rt, cookie, t, "n")
		got := getProv(t, db, "n")
		if code != http.StatusBadGateway || got.Status != store.NodeProvisionStatusFailed || !spendHeld(got) || got.ProviderServerID != "" {
			t.Fatalf("code %d row %+v", code, got)
		}
	})
	t.Run("a row that is not an unknown outcome is refused", func(t *testing.T) {
		rt, db, cookie := tagFixture(t, &tagFake{})
		saveProv(t, db, heldRow("r", "hetzner", "", "u1", spendMicros))
		if code, _ := confirmGone(rt, cookie, t, "r"); code != http.StatusConflict {
			t.Fatalf("code %d", code)
		}
	})
	t.Run("non root is forbidden", func(t *testing.T) {
		rt, db, _ := tagFixture(t, &tagFake{})
		seedBoundTestToken(t, db, "tok-ro2", "ro-secret-2", AbilityRead)
		saveUnknown(t, db, unknownRow("f"))
		rec := bearerPost(rt, "/api/v1/node-provisions/f/confirm-gone", "ro-secret-2")
		if rec.Code != http.StatusForbidden || !spendHeld(getProv(t, db, "f")) {
			t.Fatalf("code %d", rec.Code)
		}
	})
}

func TestConfirmGoneWithoutTagSearch(t *testing.T) {
	rt, db, cookie := guardFixture(t, &fakeNodeProvisioner{})
	saveUnknown(t, db, unknownRow("x"))
	if code, body := confirmGone(rt, cookie, t, "x"); code != http.StatusConflict || !strings.Contains(body, confirmGoneNeedsCheck) || !spendHeld(getProv(t, db, "x")) {
		t.Fatalf("without the flag the budget stays held: %d %s", code, body)
	}
	rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/x/confirm-gone", `{"force_console_checked":true}`)
	if rec.Code != http.StatusOK || spendHeld(getProv(t, db, "x")) {
		t.Fatalf("override: %d %s", rec.Code, rec.Body.String())
	}
	audit, _ := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
	for _, e := range audit {
		if e.Action == AuditActionNodeProvisionConfirmGone && strings.Contains(e.Detail, `"outcome":"forced"`) {
			return
		}
	}
	t.Fatal("the override must be audited as forced")
}

func TestConfirmGoneForceNeverOverridesLookupFailure(t *testing.T) {
	rt, db, cookie := tagFixture(t, &tagFake{tagErr: errors.New("down")})
	saveUnknown(t, db, unknownRow("n"))
	rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/n/confirm-gone", `{"force_console_checked":true}`)
	if rec.Code != http.StatusBadGateway || !spendHeld(getProv(t, db, "n")) {
		t.Fatalf("code %d", rec.Code)
	}
}

func TestConfirmGoneWaitsForSlowCreate(t *testing.T) {
	const force = `{"force_console_checked":true}`
	recent := unknownRow("s")
	recent.UpdatedAt = time.Now()
	t.Run("empty search inside the window changes nothing", func(t *testing.T) {
		rt, db, cookie := tagFixture(t, &tagFake{})
		saveUnknown(t, db, recent)
		rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/s/confirm-gone", force)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), confirmGoneUnanswered) || !spendHeld(getProv(t, db, "s")) {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("console check inside the window changes nothing", func(t *testing.T) {
		rt, db, cookie := guardFixture(t, &fakeNodeProvisioner{})
		saveUnknown(t, db, recent)
		rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/s/confirm-gone", force)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), confirmGoneUnanswered) || !spendHeld(getProv(t, db, "s")) {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("a found server is adopted without waiting", func(t *testing.T) {
		rt, db, cookie := tagFixture(t, &tagFake{refs: []plugin.ServerRef{{ID: "srv-9"}}})
		saveUnknown(t, db, recent)
		if code, body := confirmGone(rt, cookie, t, "s"); code != http.StatusOK || getProv(t, db, "s").ProviderServerID != "srv-9" {
			t.Fatalf("%d %s", code, body)
		}
	})
	t.Run("the window follows the create timeout setting", func(t *testing.T) {
		t.Setenv(nodeProvisionCreateTimeoutEnv, "4h")
		rt, db, cookie := tagFixture(t, &tagFake{})
		saveUnknown(t, db, unknownRow("w"))
		if code, body := confirmGone(rt, cookie, t, "w"); code != http.StatusConflict || !spendHeld(getProv(t, db, "w")) {
			t.Fatalf("%d %s", code, body)
		}
	})
}

func TestConfirmGoneDistrustsChangedCredential(t *testing.T) {
	notFound := &fakeNodeProvisioner{getErr: &provision.ProviderError{Status: http.StatusNotFound}}
	withID := func(p store.NodeProvision) store.NodeProvision { p.ProviderServerID = "srv-1"; return p }
	account := func(created, updated time.Duration) func(*testing.T, *Router, *store.DB) {
		return func(t *testing.T, _ *Router, db *store.DB) {
			t.Helper()
			now := time.Now()
			if err := db.CreateCloudAccount(context.Background(), store.CloudAccount{ID: "hetzner-default", Provider: "hetzner", AuthMethod: "static",
				CreatedAt: now.Add(created), UpdatedAt: now.Add(updated)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	rotated := func(_ *testing.T, rt *Router, _ *store.DB) {
		rt.nodeProviderSecrets.(*datedSecrets).updatedAt = time.Now().Add(-time.Hour)
	}
	unreadable := func(_ *testing.T, rt *Router, _ *store.DB) {
		rt.nodeProviderSecrets.(*datedSecrets).listErr = errors.New("down")
	}
	tests := []struct {
		name    string
		fake    NodeProvisioner
		row     store.NodeProvision
		setup   func(*testing.T, *Router, *store.DB)
		trusted bool
	}{
		{name: "credential replaced, empty search", fake: &tagFake{}, row: unknownRow("c"), setup: rotated},
		{name: "credential replaced, 404", fake: notFound, row: withID(unknownRow("c")), setup: rotated},
		{name: "credential age unreadable", fake: &tagFake{}, row: unknownRow("c"), setup: unreadable},
		{name: "account edited", fake: &tagFake{}, row: unknownRow("c"), setup: account(-24*time.Hour, -time.Hour)},
		{name: "account recreated", fake: &tagFake{}, row: unknownRow("c"), setup: account(-time.Hour, -time.Hour)},
		{name: "account unchanged", fake: &tagFake{}, row: unknownRow("c"), setup: account(-24*time.Hour, -24*time.Hour), trusted: true},
		{name: "404 with an unchanged credential", fake: notFound, row: withID(unknownRow("c")), setup: func(*testing.T, *Router, *store.DB) {}, trusted: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := tagFixture(t, tc.fake)
			tc.setup(t, rt, db)
			saveUnknown(t, db, tc.row)
			code, body := confirmGone(rt, cookie, t, "c")
			if tc.trusted {
				if code != http.StatusOK || spendHeld(getProv(t, db, "c")) {
					t.Fatalf("%d %s", code, body)
				}
				return
			}
			if code != http.StatusConflict || !strings.Contains(body, confirmGoneNeedsCheck) || !spendHeld(getProv(t, db, "c")) {
				t.Fatalf("an answer from another account must not release: %d %s", code, body)
			}
			rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/c/confirm-gone", `{"force_console_checked":true}`)
			if rec.Code != http.StatusOK || spendHeld(getProv(t, db, "c")) {
				t.Fatalf("console check: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestSpendLockRefusesUnpricedHeldServers(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * spendMicros})
	saveProv(t, db, heldRow("old", "hetzner", "", "u1", 0))
	v, err := rt.checkSpendBudgets(context.Background(), "hetzner", usd(spendMicros), spendRequester{ActorType: store.PrincipalTypeUser, ActorID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Refusal == nil || v.Refusal.Code != spendCodeUnpriced {
		t.Fatalf("refusal = %+v", v.Refusal)
	}
	if b := v.Refusal.Body.(spendRefusalBody); b.Unpriced != 1 {
		t.Fatalf("body = %+v", b)
	}
}

func TestResolveChargedTeam(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	ctx := context.Background()
	who := spendRequester{TeamIDs: []string{"t1", "t2"}, TeamID: "t1"}
	if _, fail, _ := rt.resolveChargedTeam(ctx, "hetzner", "t9", who); fail == nil || fail.Status != http.StatusForbidden {
		t.Fatalf("a team the caller is not in must be 403: %+v", fail)
	}
	if team, fail, _ := rt.resolveChargedTeam(ctx, "hetzner", "t2", who); fail != nil || team != "t2" {
		t.Fatalf("own team: %q %+v", team, fail)
	}
	putBudget(t, db, store.SpendBudget{ScopeType: "team", ScopeID: "t1", AmountMicros: spendMicros})
	putBudget(t, db, store.SpendBudget{ScopeType: "team", ScopeID: "t2", AmountMicros: spendMicros})
	if _, fail, _ := rt.resolveChargedTeam(ctx, "hetzner", "", who); fail == nil || fail.Code != spendCodeTeamRequired {
		t.Fatalf("several budgeted teams need team_id: %+v", fail)
	}
}

func TestRequesterLookupFailureRefusesWhenBudgetApplies(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	seedBoundTestToken(t, db, "tok-rq", "rq-secret", AbilityRoot)
	rt.tokens = failingTokenStore{rt.tokens}
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * spendMicros})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/provision", nil)
	req.Header.Set("Authorization", "Bearer rq-secret")
	_, fail := rt.requesterOrRefuse(context.Background(), req, "hetzner")
	if fail == nil || fail.Status != http.StatusInternalServerError || fail.Code != spendCodeRequesterFail {
		t.Fatalf("fail = %+v", fail)
	}
}

func TestAuditSpendKeepsTokenPrincipal(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	who := spendRequester{ActorType: store.PrincipalTypeUser, ActorID: "owner1", PrincipalType: store.PrincipalTypeToken, PrincipalID: "tok-9"}
	rt.auditSpend(context.Background(), auditActionSpendRefused, "tok", who, map[string]string{"code": "x"})
	audit, _ := db.ListAuditEntries(context.Background(), 5, nil, store.AuditEntryFilter{})
	if len(audit) == 0 || audit[0].ActorType != "token" || audit[0].ActorID != "tok-9" {
		t.Fatalf("audit = %+v", audit)
	}
}

func TestIdempotencyRetentionSettingAppliesLive(t *testing.T) {
	rt, _, _ := guardFixture(t, &fakeNodeProvisioner{})
	if got := rt.idempotencyRetention(context.Background()); got != 24*time.Hour {
		t.Fatalf("default = %v", got)
	}
	setSetting(t, rt, "provision.idempotency_retention_hours", `6`)
	if got := rt.idempotencyRetention(context.Background()); got != 6*time.Hour {
		t.Fatalf("live = %v", got)
	}
}

func TestProvisionInFlightKeyReturns409AndLookupFailure503(t *testing.T) {
	fake := &fakeNodeProvisioner{createServerID: "srv-f", createIPAddr: "4.4.4.4"}
	rt, db, cookie := guardFixture(t, fake)
	do := func() int {
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/provision", createBody("web-f1"))
		req.Header.Set(headerIdempotencyKey, "key-f")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	// A record left in flight by a crashed call: the retry must not create a second server.
	users, _ := db.ListUsers(context.Background())
	if len(users) == 0 {
		t.Fatal("no user")
	}
	sum := sha256.Sum256(append([]byte("POST /api/v1/nodes/provision?\n"), createBody("web-f1")...))
	inserted, err := db.ClaimIdempotencyRecord(context.Background(), store.IdempotencyRecord{
		Principal: store.PrincipalTypeUser + ":" + users[0].ID, Key: "key-f", Route: "POST /api/v1/nodes/provision",
		BodyHash: hex.EncodeToString(sum[:]), Status: store.IdempotencyStatusInFlight, CreatedAt: time.Now(),
	}, time.Now().Add(-time.Hour))
	if err != nil || !inserted {
		t.Fatalf("claim: %v %v", inserted, err)
	}
	if code := do(); code != http.StatusConflict || fake.createCalls != 0 {
		t.Fatalf("code %d creates %d", code, fake.createCalls)
	}
	rt.idempotency = failingLookup{rt.idempotency}
	if code := do(); code != http.StatusServiceUnavailable || fake.createCalls != 0 {
		t.Fatalf("code %d creates %d", code, fake.createCalls)
	}
}

type failingTokenStore struct{ TokenStore }

func (failingTokenStore) GetAPITokenByID(context.Context, string) (*store.APIToken, error) {
	return nil, errors.New("token store down")
}

type failingLookup struct{ IdempotencyStore }

func (failingLookup) GetIdempotencyRecord(context.Context, string, string) (store.IdempotencyRecord, bool, error) {
	return store.IdempotencyRecord{}, false, errors.New("record store down")
}

func bearerPost(rt *Router, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

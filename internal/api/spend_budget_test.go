package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

func putBudget(t *testing.T, db *store.DB, b store.SpendBudget) store.SpendBudget {
	t.Helper()
	if b.Currency == "" {
		b.Currency = "USD"
	}
	if b.Enforcement == "" {
		b.Enforcement = store.SpendEnforcementLock
	}
	now := time.Now()
	id, err := randomSpendID("bud_")
	if err != nil {
		t.Fatal(err)
	}
	b.ID, b.Period, b.CreatedAt, b.UpdatedAt = id, store.SpendPeriodMonthly, now, now
	out, err := db.PutSpendBudget(context.Background(), b, 0)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func heldRow(id, provider, team, actor string, micros int64) store.NodeProvision {
	return store.NodeProvision{
		ID: id, Name: id, Provider: provider, Status: store.NodeProvisionStatusReady, TeamID: team,
		ActorType: store.PrincipalTypeUser, ActorID: actor, PriceMonthlyMicros: micros, PriceCurrency: "USD",
		CreatedAt: time.Now().Add(-2 * time.Hour),
	}
}

func usd(micros int64) sizePrice { return sizePrice{Known: true, Micros: micros, Currency: "USD"} }

func TestSpendEnforcementMatrix(t *testing.T) {
	const m = spendMicros
	tests := []struct {
		name     string
		budget   store.SpendBudget
		rows     []store.NodeProvision
		price    sizePrice
		provider string
		wantCode string
		warn     bool
	}{
		{name: "under", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m}, price: usd(40 * m)},
		{name: "at the limit is allowed", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m},
			rows: []store.NodeProvision{heldRow("a", "hetzner", "", "u1", 60*m)}, price: usd(40 * m)},
		{name: "over", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m},
			rows: []store.NodeProvision{heldRow("a", "hetzner", "", "u1", 70*m)}, price: usd(40 * m), wantCode: spendCodeExceeded},
		{name: "unknown price fails closed", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m}, price: sizePrice{}, wantCode: spendCodePriceUnknown},
		{name: "zero price fails closed", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m}, price: sizePrice{Known: false, Currency: "USD"}, wantCode: spendCodePriceUnknown},
		{name: "currency mismatch", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m}, price: sizePrice{Known: true, Micros: 5 * m, Currency: "EUR"}, wantCode: spendCodeCurrency},
		{name: "per server cap", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m, MaxPricePerServerMicros: 30 * m}, price: usd(40 * m), wantCode: spendCodeServerPrice},
		{name: "warn mode allows over", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m, Enforcement: store.SpendEnforcementWarn},
			rows: []store.NodeProvision{heldRow("a", "hetzner", "", "u1", 90*m)}, price: usd(40 * m), warn: true},
		{name: "released stops counting", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m},
			rows: []store.NodeProvision{func() store.NodeProvision {
				p := heldRow("a", "hetzner", "", "u1", 90*m)
				p.ReleasedAt = time.Now()
				return p
			}()}, price: usd(40 * m)},
		{name: "destroyed stops counting", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m},
			rows: []store.NodeProvision{func() store.NodeProvision {
				p := heldRow("a", "hetzner", "", "u1", 90*m)
				p.Status = store.NodeProvisionStatusDestroyed
				return p
			}()}, price: usd(40 * m)},
		{name: "orphaned server counts", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m},
			rows: []store.NodeProvision{func() store.NodeProvision {
				p := heldRow("a", "hetzner", "", "u1", 90*m)
				p.Status, p.ProviderServerID, p.FailureReason = store.NodeProvisionStatusFailed, "srv-1", "enroll timed out"
				return p
			}()}, price: usd(40 * m), wantCode: spendCodeExceeded},
		{name: "unknown outcome keeps counting", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m},
			rows: []store.NodeProvision{func() store.NodeProvision {
				p := heldRow("a", "hetzner", "", "u1", 90*m)
				p.Status, p.FailureReason = store.NodeProvisionStatusFailed, "timeout"+store.NodeProvisionOutcomeUnknownNote
				return p
			}()}, price: usd(40 * m), wantCode: spendCodeExceeded},
		{name: "failed create with no server releases", budget: store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * m},
			rows: []store.NodeProvision{func() store.NodeProvision {
				p := heldRow("a", "hetzner", "", "u1", 90*m)
				p.Status, p.FailureReason = store.NodeProvisionStatusFailed, "rejected"
				return p
			}()}, price: usd(40 * m)},
		{name: "provider budget ignores other providers", budget: store.SpendBudget{ScopeType: "instance", Provider: "hetzner", AmountMicros: 100 * m},
			rows: []store.NodeProvision{heldRow("a", "digitalocean", "", "u1", 90*m)}, price: usd(40 * m)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
			putBudget(t, db, tc.budget)
			for _, r := range tc.rows {
				saveProv(t, db, r)
			}
			provider := tc.provider
			if provider == "" {
				provider = "hetzner"
			}
			v, err := rt.checkSpendBudgets(context.Background(), provider, tc.price, spendRequester{ActorType: store.PrincipalTypeUser, ActorID: "u1"})
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if v.Refusal != nil {
				got = v.Refusal.Code
			}
			if got != tc.wantCode {
				t.Fatalf("code = %q, want %q", got, tc.wantCode)
			}
			if tc.warn && len(v.Notices) == 0 {
				t.Fatal("warn mode must mark the response")
			}
			if tc.wantCode == spendCodeExceeded {
				b := v.Refusal.Body.(spendRefusalBody)
				if b.ScopeType != "instance" || b.Committed == "" || b.Projected == "" {
					t.Fatalf("refusal must name the scope and numbers: %+v", b)
				}
			}
		})
	}
}

func TestSpendBudgetRequiredForPluginProvider(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	ctx := context.Background()
	v, _ := rt.checkSpendBudgets(ctx, "acme-cloud", usd(spendMicros), spendRequester{})
	if v.Refusal == nil || v.Refusal.Code != spendCodeRequired {
		t.Fatalf("plugin provider with no budget must be refused: %+v", v.Refusal)
	}
	v, _ = rt.checkSpendBudgets(ctx, "hetzner", sizePrice{}, spendRequester{})
	if v.Refusal != nil {
		t.Fatalf("built in provider keeps today's behaviour without a budget: %+v", v.Refusal)
	}
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 10 * spendMicros})
	v, _ = rt.checkSpendBudgets(ctx, "acme-cloud", usd(spendMicros), spendRequester{})
	if v.Refusal != nil {
		t.Fatalf("plugin provider with a budget is allowed: %+v", v.Refusal)
	}
}

func TestSpendBudgetScopes(t *testing.T) {
	const m = spendMicros
	who := spendRequester{ActorType: store.PrincipalTypeUser, ActorID: "u1", TeamID: "t1"}
	tests := []struct {
		name       string
		budgets    []store.SpendBudget
		rows       []store.NodeProvision
		wantCode   string
		wantScope  string
		wantScopeI string
	}{
		{name: "team blocks while instance has room",
			budgets:  []store.SpendBudget{{ScopeType: "instance", AmountMicros: 1000 * m}, {ScopeType: "team", ScopeID: "t1", AmountMicros: 50 * m}},
			rows:     []store.NodeProvision{heldRow("a", "hetzner", "t1", "u2", 45*m)},
			wantCode: spendCodeExceeded, wantScope: "team", wantScopeI: "t1"},
		{name: "instance blocks while team has room",
			budgets:  []store.SpendBudget{{ScopeType: "instance", AmountMicros: 50 * m}, {ScopeType: "team", ScopeID: "t1", AmountMicros: 1000 * m}},
			rows:     []store.NodeProvision{heldRow("a", "hetzner", "t9", "u2", 48*m)},
			wantCode: spendCodeExceeded, wantScope: "instance"},
		{name: "user scope",
			budgets:  []store.SpendBudget{{ScopeType: "user", ScopeID: "u1", AmountMicros: 10 * m}},
			rows:     []store.NodeProvision{heldRow("a", "hetzner", "t1", "u1", 8*m)},
			wantCode: spendCodeExceeded, wantScope: "user", wantScopeI: "u1"},
		{name: "another users spend does not hit my user budget",
			budgets: []store.SpendBudget{{ScopeType: "user", ScopeID: "u1", AmountMicros: 10 * m}},
			rows:    []store.NodeProvision{heldRow("a", "hetzner", "t1", "u2", 80*m)}},
		{name: "unused team and user scopes do not matter",
			budgets: []store.SpendBudget{{ScopeType: "instance", AmountMicros: 100 * m}, {ScopeType: "team", ScopeID: "other", AmountMicros: 1 * m}},
			rows:    []store.NodeProvision{heldRow("a", "hetzner", "other", "u2", 5*m)}},
		{name: "most restrictive wins",
			budgets: []store.SpendBudget{
				{ScopeType: "instance", AmountMicros: 1000 * m},
				{ScopeType: "team", ScopeID: "t1", AmountMicros: 1000 * m},
				{ScopeType: "user", ScopeID: "u1", AmountMicros: 1000 * m, MaxPricePerServerMicros: 3 * m}},
			wantCode: spendCodeServerPrice, wantScope: "user", wantScopeI: "u1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
			for _, b := range tc.budgets {
				putBudget(t, db, b)
			}
			for _, r := range tc.rows {
				saveProv(t, db, r)
			}
			v, err := rt.checkSpendBudgets(context.Background(), "hetzner", usd(10*m), who)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantCode == "" {
				if v.Refusal != nil {
					t.Fatalf("unexpected refusal %+v", v.Refusal)
				}
				return
			}
			if v.Refusal == nil || v.Refusal.Code != tc.wantCode {
				t.Fatalf("refusal = %+v, want %s", v.Refusal, tc.wantCode)
			}
			b := v.Refusal.Body.(spendRefusalBody)
			if b.ScopeType != tc.wantScope || b.ScopeID != tc.wantScopeI {
				t.Fatalf("scope = %s/%s, want %s/%s", b.ScopeType, b.ScopeID, tc.wantScope, tc.wantScopeI)
			}
		})
	}
}

func TestSpendCreateRateCap(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 1000 * spendMicros})
	setSetting(t, rt, "provision.max_creates_per_hour", `2`)
	for _, id := range []string{"r1", "r2"} {
		p := heldRow(id, "hetzner", "", "u1", spendMicros)
		p.CreatedAt = time.Now()
		saveProv(t, db, p)
	}
	v, _ := rt.checkSpendBudgets(context.Background(), "digitalocean", usd(spendMicros), spendRequester{})
	if v.Refusal == nil || v.Refusal.Code != spendCodeRateLimited {
		t.Fatalf("refusal = %+v, want create_rate_limited across providers", v.Refusal)
	}
}

func TestSpendConcurrentCreatesRespectBudget(t *testing.T) {
	fake := &fakeNodeProvisioner{createServerID: "srv-c", createIPAddr: "1.1.1.1"}
	rt, db, cookie := guardFixture(t, fake)
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 12 * spendMicros})
	setSetting(t, rt, "provision.max_servers", `50`)
	var wg sync.WaitGroup
	var mu sync.Mutex
	created, refused := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := "web-c" + strconv.Itoa(i)
			rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/nodes/provision", createBody(name))
			mu.Lock()
			defer mu.Unlock()
			switch rec.Code {
			case http.StatusCreated:
				created++
			case http.StatusConflict:
				refused++
			default:
				t.Errorf("status %d: %s", rec.Code, rec.Body.String())
			}
		}(i)
	}
	wg.Wait()
	if created != 3 || refused != 5 {
		t.Fatalf("created %d refused %d, want 3 and 5 (12 budget, 4 each)", created, refused)
	}
}

func TestSpendRefusalBodyAndAuditHaveNoSecrets(t *testing.T) {
	rt, db, cookie := guardFixture(t, &fakeNodeProvisioner{})
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 1 * spendMicros})
	rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/nodes/provision", createBody("web-s1"))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"budget_exceeded"`) {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"scope_type":"instance"`) || strings.Contains(rec.Body.String(), "tok") && strings.Contains(rec.Body.String(), "token") {
		t.Fatalf("body %s", rec.Body.String())
	}
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if e.Action == auditActionSpendRefused {
			found = true
			if strings.Contains(e.Detail, "tok") && strings.Contains(strings.ToLower(e.Detail), "secret") {
				t.Fatalf("audit detail leaks: %s", e.Detail)
			}
		}
	}
	if !found {
		t.Fatal("refusal must be audited")
	}
}

func TestSpendCreateRecordsPriceAndTeamAndFailedReleases(t *testing.T) {
	fake := &fakeNodeProvisioner{createServerID: "srv-p", createIPAddr: "2.2.2.2"}
	rt, db, cookie := guardFixture(t, fake)
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * spendMicros})
	setSetting(t, rt, "provision.max_servers", `50`)
	rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/nodes/provision", createBody("web-p1"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	rows, _ := db.ListNodeProvisions(context.Background())
	if len(rows) != 1 || rows[0].PriceMonthlyMicros != 4*spendMicros || rows[0].PriceCurrency != "USD" || rows[0].ActorID == "" || rows[0].ActorType != store.PrincipalTypeUser {
		t.Fatalf("row = %+v", rows)
	}

	// A clear provider rejection releases the reservation, an unknown outcome keeps it.
	fake.createServerID = ""
	fake.createErr = &provision.ProviderError{Status: 422, Body: "bad size"}
	provReq(rt, cookie, t, http.MethodPost, "/api/v1/nodes/provision", createBody("web-p2"))
	fake.createErr = &provision.ProviderError{Status: 503, Body: "upstream"}
	provReq(rt, cookie, t, http.MethodPost, "/api/v1/nodes/provision", createBody("web-p3"))
	deadline := time.Now().Add(5 * time.Second)
	var rejected, unknown store.NodeProvision
	for time.Now().Before(deadline) {
		all, _ := db.ListNodeProvisions(context.Background())
		for _, p := range all {
			switch p.Name {
			case "web-p2":
				rejected = p
			case "web-p3":
				unknown = p
			}
		}
		if rejected.Status == store.NodeProvisionStatusFailed && unknown.Status == store.NodeProvisionStatusFailed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if rejected.ReleasedAt.IsZero() || spendHeld(rejected) {
		t.Fatalf("a rejected create must release: %+v", rejected)
	}
	if !unknown.ReleasedAt.IsZero() || !spendHeld(unknown) {
		t.Fatalf("an unknown outcome must keep counting: %+v", unknown)
	}
}

func TestSpendBudgetAPIWriteSummaryAndConflict(t *testing.T) {
	rt, db, cookie := guardFixture(t, &fakeNodeProvisioner{})
	put := func(body string) *httptest.ResponseRecorder {
		return provReq(rt, cookie, t, http.MethodPut, "/api/v1/spend-budgets", body)
	}
	rec := put(`{"scope_type":"instance","amount":"150.50","currency":"usd","note":"lab"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"amount":"150.5"`) || !strings.Contains(rec.Body.String(), `"version":1`) {
		t.Fatalf("put status %d %s", rec.Code, rec.Body.String())
	}
	if rec := put(`{"scope_type":"instance","amount":"200","currency":"USD","version":1}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"version":2`) {
		t.Fatalf("update status %d %s", rec.Code, rec.Body.String())
	}
	if rec := put(`{"scope_type":"instance","amount":"300","currency":"USD","version":1}`); rec.Code != http.StatusConflict {
		t.Fatalf("stale version status = %d, want 409", rec.Code)
	}
	for _, bad := range []string{
		`{"scope_type":"instance","amount":"-1","currency":"USD"}`,
		`{"scope_type":"instance","amount":"1e3","currency":"USD"}`,
		`{"scope_type":"instance","amount":"1","currency":"US"}`,
		`{"scope_type":"team","amount":"1","currency":"USD"}`,
		`{"scope_type":"instance","scope_id":"x","amount":"1","currency":"USD"}`,
		`{"scope_type":"instance","amount":"99999999","currency":"USD"}`,
	} {
		if rec := put(bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s status = %d, want 400", bad, rec.Code)
		}
	}
	saveProv(t, db, heldRow("sum1", "hetzner", "", "u1", 50*spendMicros))
	rec = provReq(rt, cookie, t, http.MethodGet, "/api/v1/spend-budgets/summary", "")
	for _, want := range []string{`"committed":"50"`, `"remaining":"150"`, `"percent":25`, `"state":"ok"`, `"id":"sum1"`} {
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("summary missing %s: %d %s", want, rec.Code, rec.Body.String())
		}
	}
	list := provReq(rt, cookie, t, http.MethodGet, "/api/v1/spend-budgets", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"scope_type":"instance"`) {
		t.Fatalf("list %d %s", list.Code, list.Body.String())
	}
	all, _ := db.ListSpendBudgets(context.Background())
	if rec := provReq(rt, cookie, t, http.MethodDelete, "/api/v1/spend-budgets/"+all[0].ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete status %d", rec.Code)
	}
}

func TestSpendBudgetMemberCannotWriteAndSeesOnlyOwn(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	seedBoundTestToken(t, db, "tok-ro", "ro-secret-token", AbilityRead)
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * spendMicros})
	putBudget(t, db, store.SpendBudget{ScopeType: "team", ScopeID: "other-team", AmountMicros: 5 * spendMicros})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/spend-budgets", strings.NewReader(`{"scope_type":"instance","amount":"1","currency":"USD"}`))
	req.Header.Set("Authorization", "Bearer ro-secret-token")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read token write status = %d, want 403", rec.Code)
	}
	saveProv(t, db, heldRow("hidden", "hetzner", "other-team", "u9", 3*spendMicros))
	got := bearerGet(rt, "/api/v1/spend-budgets/summary", "ro-secret-token")
	if got.Code != http.StatusOK || strings.Contains(got.Body.String(), "other-team") || strings.Contains(got.Body.String(), `"id":"hidden"`) {
		t.Fatalf("member summary leaks another team: %d %s", got.Code, got.Body.String())
	}
	if !strings.Contains(got.Body.String(), `"servers_restricted":true`) {
		t.Fatalf("instance servers must be restricted for a member: %s", got.Body.String())
	}
}

func TestMicrosConversionBounds(t *testing.T) {
	ok := map[string]int64{"0": 0, "1": 1_000_000, "49.90": 49_900_000, "0.000001": 1, "0.0000005": 1, "0.0000004": 0, ".5": 500_000, "5.": 5_000_000, "999999999999": 999_999_999_999_000_000}
	for in, want := range ok {
		if got, valid := parseMicros(in); !valid || got != want {
			t.Errorf("parseMicros(%q) = %d,%v want %d", in, got, valid, want)
		}
	}
	for _, in := range []string{"", "-1", "1e3", "abc", "1.2.3", ".", "1,5", "99999999999999999999", "9999999999999999999", "18446744073709.551617", "9223372036854.775808"} {
		if _, valid := parseMicros(in); valid {
			t.Errorf("parseMicros(%q) must be invalid", in)
		}
	}
	for in, want := range map[int64]string{0: "0", 1: "0.000001", 49_900_000: "49.9", 1_000_000: "1", 150_500_000: "150.5"} {
		if got := formatMicros(in); got != want {
			t.Errorf("formatMicros(%d) = %q want %q", in, got, want)
		}
	}
}

func TestProvisionIdempotencyOneKeyOneServer(t *testing.T) {
	fake := &fakeNodeProvisioner{createServerID: "srv-i", createIPAddr: "3.3.3.3"}
	rt, db, cookie := guardFixture(t, fake)
	_ = db
	do := func(body string) *httptest.ResponseRecorder {
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/provision", body)
		req.Header.Set(headerIdempotencyKey, "key-1")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = do(createBody("web-i1")).Code
		}(i)
	}
	wg.Wait()
	for _, c := range codes {
		if c != http.StatusCreated {
			t.Fatalf("codes = %v, want all 201 (one create, the rest replayed)", codes)
		}
	}
	if fake.createCalls != 1 {
		t.Fatalf("createCalls = %d, want 1", fake.createCalls)
	}
	if rec := do(createBody("web-i2")); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("same key with another body = %d, want 422", rec.Code)
	}
}

func TestSpendBudgetDeleteNeedsRootAndKeepsTheBudget(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	seedBoundTestToken(t, db, "tok-ro-del", "ro-del-secret", AbilityRead)
	b := putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 100 * spendMicros})
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/spend-budgets/"+b.ID, nil)
	req.Header.Set("Authorization", "Bearer ro-del-secret")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read token delete = %d, want 403", rec.Code)
	}
	if _, err := db.GetSpendBudget(req.Context(), b.ID); err != nil {
		t.Fatalf("budget must survive a forbidden delete: %v", err)
	}
}

func TestSpendBudgetSummaryAppliesIgnoresTheTeamSwitcher(t *testing.T) {
	rt, db, _ := guardFixture(t, &fakeNodeProvisioner{})
	ctx := context.Background()
	if err := db.SaveOrganization(ctx, store.Organization{ID: "t-hidden", Name: "hidden"}); err != nil {
		t.Fatal(err)
	}
	u, err := rt.createLocalUserInTeam(ctx, "admin@hidden.test", "", teamMatrixPassword, []string{AbilityRoot}, "t-hidden", store.TeamRoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	putBudget(t, db, store.SpendBudget{ScopeType: "team", ScopeID: "t-hidden", AmountMicros: 100 * spendMicros})
	// The switcher shows another team only.
	narrowed := context.WithValue(ctx, teamScopeKey{}, &teamScope{roles: map[string]string{store.DefaultTeamID: store.TeamRoleOwner}})
	req := authedRequest(t, sessionCookieForTest(t, rt, u.ID), http.MethodGet, "/api/v1/spend-budgets/summary", "").WithContext(narrowed)
	rec := httptest.NewRecorder()
	rt.handleSpendBudgetSummary(rec, req)
	var res spendSummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	for _, row := range res.Scopes {
		if row.ScopeID == "t-hidden" && row.Applies {
			return
		}
	}
	t.Fatalf("the caller's own team budget must apply whatever the switcher shows: %s", rec.Body.String())
}

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/authrecovery"
	"github.com/glincker/levelrail/internal/store"
)

const recoveryTestAddr = "jane@example.com"

type recoverySender struct {
	mu   sync.Mutex
	db   *store.DB
	err  error
	sent []string
}

func (s *recoverySender) Configured(context.Context) bool { return true }

func (s *recoverySender) Send(ctx context.Context, to, _, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, to)
	if s.err != nil {
		return s.err
	}
	return s.db.InsertEmailDelivery(ctx, store.EmailDelivery{Kind: recoveryTestKind, Status: store.EmailDeliverySent, Provider: "fake"}, to, false)
}

func newRecoveryHarness(t *testing.T) (*mfaHarness, *recoverySender, *alerting.DB) {
	t.Helper()
	snd := &recoverySender{}
	adb := newTestAlertingDB(t)
	h := newMFAHarness(t, WithEmailSender(snd), WithInbox(adb))
	snd.db = h.db
	if err := h.db.UpdateUserEmail(context.Background(), h.userID, recoveryTestAddr); err != nil {
		t.Fatal(err)
	}
	return h, snd, adb
}

func recoveryStatus(t *testing.T, h *mfaHarness) (accountRecoveryResponse, string) {
	t.Helper()
	rec := h.do(http.MethodGet, "/api/v1/auth/recovery-status", "")
	var out accountRecoveryResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	return out, rec.Body.String()
}

func TestRecoveryStatusMasksEmailAndStartsNotSafe(t *testing.T) {
	h, _, _ := newRecoveryHarness(t)
	out, raw := recoveryStatus(t, h)
	if strings.Contains(raw, recoveryTestAddr) || out.Email != "j***@example.com" {
		t.Fatalf("email not masked: %s", raw)
	}
	if out.Level == "safe" {
		t.Fatalf("level safe before any verified delivery: %s", raw)
	}
}

func TestRecoveryStatusBareUsernameHasNoEmail(t *testing.T) {
	h, snd, _ := newRecoveryHarness(t)
	ctx := context.Background()
	if err := h.db.UpdateUserEmail(ctx, h.userID, "admin"); err != nil {
		t.Fatal(err)
	}
	// Another admin's good test send must not count for this account.
	if err := snd.Send(ctx, "other@example.com", "", ""); err != nil {
		t.Fatal(err)
	}
	out, raw := recoveryStatus(t, h)
	if out.Level == authrecovery.LevelSafe || out.DeliveryVerifiedAt != nil {
		t.Fatalf("bare username counted as verified: %s", raw)
	}
	want := authrecovery.Path{ID: authrecovery.PathAccountEmail, Scope: authrecovery.ScopeAccount, State: authrecovery.StateMissing, Fix: authrecovery.FixAddAccountEmail}
	if !slices.Contains(out.Paths, want) {
		t.Fatalf("add email fix not offered: %s", raw)
	}
}

func TestRecoveryTestEmailOwnAddressOnly(t *testing.T) {
	h, snd, _ := newRecoveryHarness(t)
	rec := h.do(http.MethodPost, "/api/v1/auth/recovery-status/test-email", `{"to":"victim@example.org","step_up":{"password":"`+testAdminPassword+`"}}`)
	if rec.Code != http.StatusBadRequest || len(snd.sent) != 0 {
		t.Fatalf("body address: code %d sent %v", rec.Code, snd.sent)
	}
	rec = h.do(http.MethodPost, "/api/v1/auth/recovery-status/test-email", `{"step_up":{"password":"`+testAdminPassword+`"}}`)
	if rec.Code != http.StatusOK || len(snd.sent) != 1 || snd.sent[0] != recoveryTestAddr {
		t.Fatalf("own send: code %d sent %v body %s", rec.Code, snd.sent, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), recoveryTestAddr) {
		t.Fatalf("full address leaked: %s", rec.Body.String())
	}
	out, _ := recoveryStatus(t, h)
	if out.DeliveryVerifiedAt == nil {
		t.Fatal("delivery not marked verified after a good test")
	}
}

func TestRecoveryTestEmailNeedsStepUp(t *testing.T) {
	h, snd, _ := newRecoveryHarness(t)
	rec := h.do(http.MethodPost, "/api/v1/auth/recovery-status/test-email", `{}`)
	if rec.Code != http.StatusForbidden || len(snd.sent) != 0 {
		t.Fatalf("code %d sent %v", rec.Code, snd.sent)
	}
}

func TestRecoveryTestEmailRedactsFailure(t *testing.T) {
	h, snd, _ := newRecoveryHarness(t)
	snd.err = errors.New("smtp auth failed for hunter2-password at mail.internal.example:587")
	rec := h.do(http.MethodPost, "/api/v1/auth/recovery-status/test-email", `{"step_up":{"password":"`+testAdminPassword+`"}}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("code %d", rec.Code)
	}
	if b := rec.Body.String(); strings.Contains(b, "hunter2") || strings.Contains(b, "mail.internal") {
		t.Fatalf("failure leaked provider text: %s", b)
	}
}

func TestRecoveryTestEmailRateLimited(t *testing.T) {
	t.Setenv(envSysEmailPerHour, "2")
	h, _, _ := newRecoveryHarness(t)
	body := `{"step_up":{"password":"` + testAdminPassword + `"}}`
	var last int
	for range 3 {
		last = h.do(http.MethodPost, "/api/v1/auth/recovery-status/test-email", body).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("third send code = %d", last)
	}
}

func TestRecoveryNudgeOncePerWindow(t *testing.T) {
	h, _, adb := newRecoveryHarness(t)
	for range 3 {
		recoveryStatus(t, h)
	}
	rows, err := adb.ListHistory(context.Background(), alerting.HistoryFilter{RuleID: recoveryNudgeRuleID, Limit: 20})
	if err != nil || len(rows) != 1 {
		t.Fatalf("nudges = %d err %v", len(rows), err)
	}
}

func TestRecoveryStatusNarrowTokenGetsNoRootDetails(t *testing.T) {
	h, _, _ := newRecoveryHarness(t)
	code, tok := mintToken(t, h.rt, h.cookie, `{"name":"narrow","abilities":["read"]}`)
	if code != http.StatusCreated {
		t.Fatalf("mint token = %d", code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/recovery-status", nil)
	req.Header.Set("Authorization", "Bearer "+tok.Token)
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, req)
	var out accountRecoveryResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	if len(out.HostCommands) != 0 || out.DeliveryVerifiedAt != nil || out.Nudge {
		t.Fatalf("read token saw root details: %s", rec.Body.String())
	}
	if full, raw := recoveryStatus(t, h); len(full.HostCommands) == 0 {
		t.Fatalf("root session lost host commands: %s", raw)
	}
}

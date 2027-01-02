package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/mail"
	"github.com/glincker/levelrail/internal/mail/demo"
	"github.com/glincker/levelrail/internal/maildelivery"
	"github.com/glincker/levelrail/internal/store"
)

// deliveryEngine serves a fixed queue and records what was asked of it.
type deliveryEngine struct {
	*demo.Engine
	queue   []mail.QueueEntry
	err     error
	retried []int64
	failed  []int64
	// retryErr fails only the retry call.
	retryErr error
}

func (e *deliveryEngine) QueueList(context.Context, int) ([]mail.QueueEntry, error) {
	return e.queue, e.err
}

func (e *deliveryEngine) QueueEntries(_ context.Context, ids []int64) ([]mail.QueueEntry, error) {
	var out []mail.QueueEntry
	for _, q := range e.queue {
		if slices.Contains(ids, q.ID) {
			out = append(out, q)
		}
	}
	return out, e.err
}

func (e *deliveryEngine) RetryMessages(_ context.Context, ids []int64) (int, error) {
	e.retried = append(e.retried, ids...)
	return len(ids), cmp.Or(e.retryErr, e.err)
}

func (e *deliveryEngine) FailMessages(_ context.Context, ids []int64) (int, error) {
	e.failed = append(e.failed, ids...)
	return len(ids), e.err
}

const deliveryPTR = "421 4.7.23 The IP address sending this message does not have a PTR record setup"

func deliveryRouter(t *testing.T) (*Router, *store.DB, *deliveryEngine) {
	t.Helper()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "mail-mox", Image: "r.xmox.nl/mox:v0.0.17", Port: 8080, TemplateID: mailTemplateID}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-3 * time.Hour)
	next := time.Now().Add(time.Hour)
	entry := func(id int64, domain, answer string) mail.QueueEntry {
		return mail.QueueEntry{ID: id, RecipientDomain: domain, Queued: old, NextAttempt: next, Attempts: 3, LastError: answer}
	}
	held, last := entry(2, "far.example", deliveryPTR), entry(3, "far.example", deliveryPTR)
	held.Hold, last.LastTry = true, true
	e := &deliveryEngine{Engine: demo.NewEngine(), queue: []mail.QueueEntry{
		entry(1, "far.example", deliveryPTR), held, last, entry(4, "corp.example", "550 5.1.1 User unknown"),
	}}
	rt.mail.engine = func(context.Context, string) (mail.Engine, error) { return e, nil }
	return rt, db, e
}

func deliveryCall(t *testing.T, rt *Router, cookie *http.Cookie, method, path, body string, out any) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s = %d %s: %v", method, path, rec.Code, rec.Body, err)
		}
	}
	return rec
}

const (
	deliveryPath = "/api/v1/mail/delivery"
	retryPath    = "/api/v1/mail/queue/retry"
	dropPath     = "/api/v1/mail/queue/drop"
)

func TestMailDeliveryExplainsAndNeverHidesAFailedRead(t *testing.T) {
	t.Parallel()
	rt, db, e := deliveryRouter(t)
	admin := loginTestSession(t, rt, db)
	var got mailDeliveryResponse
	if rec := deliveryCall(t, rt, admin, http.MethodGet, deliveryPath, "", &got); rec.Code != http.StatusOK {
		t.Fatalf("delivery = %d %s", rec.Code, rec.Body)
	}
	if got.Queue.Stuck != 4 || len(got.Queue.Groups) != 2 || got.Queue.Groups[0].Cause != maildelivery.CauseReverseName || !got.CanAct || got.Check != nil {
		t.Errorf("delivery = %+v", got)
	}
	items := rt.mailDeliveryAttentionItems(authedRequest(t, admin, http.MethodGet, "/", ""), []string{AbilityRoot}, time.Now())
	if len(items) != 1 || items[0].Kind != attentionMailStuck || !strings.HasPrefix(items[0].Title, "3 ") {
		t.Errorf("attention = %+v, want the three that are not on hold", items)
	} else if c := items[0].Params["cause"]; !maildelivery.KnownCause(c) {
		t.Errorf("cause param = %q, want one the retry call accepts", c)
	}

	e.err = errors.New("response too large")
	for range mailUnreadBeforeItem {
		rt.mail.delivery.missedRead("mail-mox")
		if rec := deliveryCall(t, rt, admin, http.MethodGet, deliveryPath, "", nil); rec.Code < 500 || strings.Contains(rec.Body.String(), `"stuck"`) {
			t.Errorf("failed read = %d %s, want an error and no count", rec.Code, rec.Body)
		}
	}
	items = rt.mailDeliveryAttentionItems(authedRequest(t, admin, http.MethodGet, "/", ""), []string{AbilityRoot}, time.Now())
	if len(items) == 0 || items[0].Kind != attentionMailQueueUnread {
		t.Errorf("attention = %+v, want the unread queue first", items)
	}
}

func TestMailQueueRetry(t *testing.T) {
	t.Parallel()
	rt, db, e := deliveryRouter(t)
	admin := loginTestSession(t, rt, db)
	for _, body := range []string{`{}`, `{"cause":"everything"}`, `{"ids":[1]}`, `{"cause":"reverse_name","ids":[]}`} {
		if rec := deliveryCall(t, rt, admin, http.MethodPost, retryPath, body, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("retry %s = %d, want 400", body, rec.Code)
		}
	}
	e.err = errors.New("down")
	if rec := deliveryCall(t, rt, admin, http.MethodPost, retryPath, `{"cause":"reverse_name"}`, nil); rec.Code < 500 {
		t.Errorf("unreadable queue = %d, want an error", rec.Code)
	}
	e.err = nil
	var got mailQueueRetryResponse
	if rec := deliveryCall(t, rt, admin, http.MethodPost, retryPath, `{"cause":"reverse_name"}`, &got); rec.Code != http.StatusOK {
		t.Fatalf("retry = %d %s", rec.Code, rec.Body)
	}
	if !slices.Equal(e.retried, []int64{1}) || got.SkippedHeld != 1 || got.SkippedLastTry != 1 {
		t.Errorf("retried %v, response %+v: held mail and last tries must stay", e.retried, got)
	}
	rec := deliveryCall(t, rt, admin, http.MethodPost, retryPath, `{"cause":"reverse_name"}`, nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || len(e.retried) != 1 {
		t.Errorf("second retry = %d, retried %v, want 429", rec.Code, e.retried)
	}
	e.queue[0].LastError = "451 4.7.1 greylisted"
	if rec := deliveryCall(t, rt, admin, http.MethodPost, retryPath, `{"cause":"greylisting","ids":[1]}`, nil); rec.Code != http.StatusTooManyRequests || len(e.retried) != 1 {
		t.Errorf("same message with a new cause = %d, retried %v, want 429", rec.Code, e.retried)
	}
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, a := range entries {
		if a.Action == auditMailQueueRetry {
			rows++
			if !strings.Contains(a.Detail, "far.example") || strings.Contains(a.Detail, "@") {
				t.Errorf("audit detail = %s", a.Detail)
			}
		}
	}
	if rows != 1 {
		t.Errorf("audit rows = %d, want one per receiving domain", rows)
	}
}

func TestMailRetrySlotAndSenderDomain(t *testing.T) {
	t.Parallel()
	rt, db, e := deliveryRouter(t)
	admin := loginTestSession(t, rt, db)
	e.queue[0].SenderDomain, e.queue[2].SenderDomain, e.queue[2].LastTry = "a.example", "b.example", false
	const body = `{"cause":"reverse_name","sender_domain":"a.example"}`
	e.retryErr = &mail.Error{Kind: mail.ErrInvalid, Message: "no"}
	if rec := deliveryCall(t, rt, admin, http.MethodPost, retryPath, body, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("refused retry = %d", rec.Code)
	}
	e.retried, e.retryErr = nil, context.DeadlineExceeded
	if rec := deliveryCall(t, rt, admin, http.MethodPost, retryPath, body, nil); rec.Code != http.StatusBadGateway || !slices.Equal(e.retried, []int64{1}) {
		t.Fatalf("timed out retry = %d, retried %v, want 502 for that domain's message after a clear refusal", rec.Code, e.retried)
	}
	e.retryErr = nil
	if rec := deliveryCall(t, rt, admin, http.MethodPost, retryPath, body, nil); rec.Code != http.StatusTooManyRequests {
		t.Errorf("retry after a timeout = %d, want 429: the mail may be on its way", rec.Code)
	}
}

func TestMailQueueDropIsBoundToWhatWasShown(t *testing.T) {
	t.Parallel()
	rt, db, e := deliveryRouter(t)
	admin := loginTestSession(t, rt, db)
	for _, body := range []string{`{}`, `{"ids":[]}`, `{"ids":[4]}`} {
		if rec := deliveryCall(t, rt, admin, http.MethodPost, dropPath, body, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("drop %s = %d, want 400", body, rec.Code)
		}
	}
	var plan mailQueueDropResponse
	deliveryCall(t, rt, admin, http.MethodPost, dropPath, `{"ids":[4,99],"dry_run":true}`, &plan)
	if plan.Count != 1 || plan.Skipped != 1 || plan.PlanHash == "" || len(e.failed) != 0 {
		t.Fatalf("plan = %+v, failed %v", plan, e.failed)
	}
	confirm := `{"ids":[4,99],"plan_hash":"` + plan.PlanHash + `"`
	if rec := deliveryCall(t, rt, admin, http.MethodPost, dropPath, confirm+`}`, nil); rec.Code == http.StatusOK || len(e.failed) != 0 {
		t.Errorf("drop without step-up = %d, failed %v", rec.Code, e.failed)
	}
	proof := `,"step_up":{"method":"password","password":"` + testAdminPassword + `"}}`
	e.queue[3].Hold = true
	if rec := deliveryCall(t, rt, admin, http.MethodPost, dropPath, confirm+proof, nil); rec.Code != http.StatusConflict || len(e.failed) != 0 {
		t.Errorf("stale plan = %d, failed %v, want 409", rec.Code, e.failed)
	}
	e.queue[3].Hold = false
	if rec := deliveryCall(t, rt, admin, http.MethodPost, dropPath, confirm+proof, nil); rec.Code != http.StatusOK || !slices.Equal(e.failed, []int64{4}) {
		t.Errorf("drop = %d %s, failed %v", rec.Code, rec.Body, e.failed)
	}
}

func TestMailDeliveryRefusesAgentsAndHidesADeniedApp(t *testing.T) {
	t.Parallel()
	rt, db, e := deliveryRouter(t)
	admin := loginTestSession(t, rt, db)
	const plain = "mail-agent-token"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "bot", Name: "bot", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRead, AbilityReadSensitive, AbilityWriteSensitive}, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		retryPath: `{"cause":"reverse_name"}`, dropPath: `{"ids":[4],"dry_run":true}`, deliveryPath + "/check": `{}`,
	} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("agent on %s = %d %s, want 403", path, rec.Code, rec.Body)
		}
	}
	narrow := restrictedFleetUser(t, rt, db, "app:mail-mox")
	// Leaving the app out must not be a way around the policy, and must not say how much is stuck.
	for _, body := range []string{`{"cause":"reverse_name"}`, `{"app":"mail-mox","cause":"reverse_name"}`} {
		rec := deliveryCall(t, rt, narrow, http.MethodPost, retryPath, body, nil)
		if rec.Code < 400 || rec.Code >= 500 || strings.Contains(rec.Body.String(), "far.example") || len(e.retried) != 0 {
			t.Errorf("denied caller, %s = %d %s, retried %v", body, rec.Code, rec.Body, e.retried)
		}
	}
	deliveryCall(t, rt, admin, http.MethodGet, deliveryPath, "", nil)
	if items := rt.mailDeliveryAttentionItems(authedRequest(t, narrow, http.MethodGet, "/", ""), []string{AbilityRead, AbilityReadSensitive}, time.Now()); len(items) != 0 {
		t.Errorf("denied caller sees %+v", items)
	}
}

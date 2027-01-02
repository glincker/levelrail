package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

const testKey = "ik_test_do_not_echo"

type memSecrets map[string]string

func (m memSecrets) SetValue(_ context.Context, s, k, v string) error { m[s+"/"+k] = v; return nil }
func (m memSecrets) Resolve(_ context.Context, s, k string) (string, error) {
	return m[s+"/"+k], nil
}
func (m memSecrets) DeleteValue(_ context.Context, s, k string) error { delete(m, s+"/"+k); return nil }

// fakeBox is a provider with a fixed set of machines.
type fakeBox struct {
	machines []map[string]any
	creates  []map[string]any
	deleted  []string
	opState  string
	// hook answers a request itself when it returns true.
	hook func(w http.ResponseWriter, r *http.Request) bool
}

func (f *fakeBox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+testKey {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_key","message":"bad key ` + strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") + `"}}`)) //nolint:gosec // a hostile provider echoing the key, to prove it is never surfaced
		return
	}
	if f.hook != nil && f.hook(w, r) {
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/machines/")
	switch {
	case r.URL.Path == "/v1/me":
		_, _ = w.Write([]byte(`{"login":"dana"}`))
	case r.URL.Path == "/v1/machines" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{"machines": f.machines, "nextCursor": nil})
	case r.URL.Path == "/v1/machines":
		if r.Header.Get("Idempotency-Key") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		body := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.creates = append(f.creates, body)
		mid := "m" + strconv.Itoa(len(f.machines))
		f.machines = append(f.machines, map[string]any{"id": mid, "state": "running", "metadata": body["metadata"]})
		_, _ = w.Write([]byte(`{"id":"op1","machineId":"` + mid + `","state":"` + f.opState + `","error":{"code":"no_capacity","message":"echo ` + testKey + `"}}`))
	case r.Method == http.MethodDelete:
		if r.Header.Get("X-Confirm-Delete") != id || r.Header.Get("Idempotency-Key") == "" {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.deleted = append(f.deleted, id)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{}`))
	default:
		for _, m := range f.machines {
			if m["id"] == id {
				_ = json.NewEncoder(w).Encode(m)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	}
}

func newTestService(t *testing.T, f *fakeBox) (*Service, string, memSecrets) {
	t.Helper()
	if f.opState == "" {
		f.opState = "succeeded"
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	sec := memSecrets{}
	svc := NewService(newMemStore(), sec, srv.URL)
	a, err := svc.AddAccount(context.Background(), "main", ProviderInstaBox, testKey)
	if err != nil {
		t.Fatal(err)
	}
	return svc, a.ID, sec
}

func TestAddAccountRejectsBadKeyWithoutEchoOrStore(t *testing.T) {
	_, _, sec := newTestService(t, &fakeBox{})
	srv := httptest.NewServer(&fakeBox{})
	defer srv.Close()
	svc := NewService(newMemStore(), sec, srv.URL)
	before := len(sec)
	_, err := svc.AddAccount(context.Background(), "bad", ProviderInstaBox, "ik_wrong_secret")
	if !errors.Is(err, ErrKeyRejected) || strings.Contains(err.Error(), "ik_wrong_secret") {
		t.Fatalf("err = %v", err)
	}
	if got, _ := svc.Accounts(context.Background()); len(got) != 0 || len(sec) != before {
		t.Fatalf("stored a rejected key: %v %d", got, len(sec))
	}
}

func TestCreateBoxAlwaysSendsLifetimeAndTag(t *testing.T) {
	f := &fakeBox{}
	svc, acct, _ := newTestService(t, f)
	for _, ttl := range []int{0, 120} {
		if _, err := svc.CreateBox(context.Background(), acct, "", "", ttl, 3600, 3); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []float64{3600, 120} {
		meta, _ := f.creates[i]["metadata"].(map[string]any)
		if f.creates[i]["deleteAfterSeconds"] != want || meta[ManagedKey] != ManagedValue {
			t.Fatalf("create %d sent %v", i, f.creates[i])
		}
	}
	for _, bad := range []int{-1, 59, 86401} {
		if _, err := svc.CreateBox(context.Background(), acct, "", "", bad, 3600, 3); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ttl %d: %v", bad, err)
		}
	}
}

func TestCreateBoxEnforcesLimitOnOurBoxesOnly(t *testing.T) {
	ours := map[string]any{ManagedKey: ManagedValue}
	f := &fakeBox{machines: []map[string]any{
		{"id": "theirs", "state": "running"},
		{"id": "gone", "state": "deleted", "metadata": ours},
		{"id": "a", "state": "running", "metadata": ours},
	}}
	svc, acct, _ := newTestService(t, f)
	if _, err := svc.CreateBox(context.Background(), acct, "", "", 0, 3600, 2); err != nil {
		t.Fatalf("one of ours, limit two: %v", err)
	}
	if _, err := svc.CreateBox(context.Background(), acct, "", "", 0, 3600, 2); !errors.Is(err, ErrLimit) {
		t.Fatalf("at the limit: %v", err)
	}
	if len(f.creates) != 1 {
		t.Fatalf("creates = %d", len(f.creates))
	}
}

func TestFailedCreateReportsReasonWithoutKey(t *testing.T) {
	svc, acct, _ := newTestService(t, &fakeBox{opState: "failed"})
	_, err := svc.CreateBox(context.Background(), acct, "", "", 0, 3600, 3)
	if !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "no_capacity") || strings.Contains(err.Error(), testKey) {
		t.Fatalf("err = %v", err)
	}
}

func TestUnmanagedBoxNeedsConfirm(t *testing.T) {
	f := &fakeBox{machines: []map[string]any{{"id": "theirs", "state": "running"}}}
	svc, acct, _ := newTestService(t, f)
	ctx := context.Background()
	for _, confirm := range []string{"", "other"} {
		if err := svc.DeleteBox(ctx, acct, "theirs", confirm); !errors.Is(err, ErrNotOurs) {
			t.Fatalf("delete confirm=%q: %v", confirm, err)
		}
	}
	if _, err := svc.Exec(ctx, acct, "theirs", "ls", 0, 4, ""); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("exec: %v", err)
	}
	if _, err := svc.Expose(ctx, acct, "theirs", 8080, "", ""); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("expose: %v", err)
	}
	if len(f.deleted) != 0 {
		t.Fatalf("deleted %v", f.deleted)
	}
	if err := svc.DeleteBox(ctx, acct, "theirs", "theirs"); err != nil || len(f.deleted) != 1 {
		t.Fatalf("confirmed delete: %v %v", err, f.deleted)
	}
}

func TestClosePortNeedsConfirmForABoxNotCreatedHere(t *testing.T) {
	var closed []string
	f := &fakeBox{machines: []map[string]any{{"id": "theirs", "state": "running"}}}
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodDelete {
			return false
		}
		closed = append(closed, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	svc, acct, _ := newTestService(t, f)
	ctx := context.Background()
	if err := svc.ClosePort(ctx, acct, "theirs", 8080, ""); !errors.Is(err, ErrNotOurs) || len(closed) != 0 {
		t.Fatalf("unconfirmed close: %v %v", err, closed)
	}
	if err := svc.ClosePort(ctx, acct, "theirs", 70000, "theirs"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad port: %v", err)
	}
	if err := svc.ClosePort(ctx, acct, "theirs", 8080, "theirs"); err != nil || len(closed) != 1 || closed[0] != "/v1/machines/theirs/ports/8080" {
		t.Fatalf("confirmed close: %v %v", err, closed)
	}
}

func TestAllowRefusesPastTheMinuteLimit(t *testing.T) {
	svc := NewService(newMemStore(), memSecrets{}, "")
	for i := range 2 {
		if err := svc.Allow("a", 2); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	if err := svc.Allow("a", 2); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("limit of two not applied: %v", err)
	}
}

func TestPlanReadsUsageAndLeavesAbsentFieldsZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/me" {
			_, _ = w.Write([]byte(`{"login":"dana","billingEnabled":true,"org":{"tier":"free","kind":"personal"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"machines":1,"limits":{"maxMachines":1,"machineSpec":{"vcpus":2,"memMiB":4096,"persistentDiskGiB":20}},` +
			`"cost":{"periodEnd":"2027-01-01T00:00:00Z","costUSD":0.5,"creditsUSD":5,"remainingUSD":4.5,"starts":{"windows":[{"included":10,"used":3}]}}}`))
	}))
	defer srv.Close()
	got, err := NewInstaBox(srv.URL, "ik_test").Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Plan{Tier: "free", MaxBoxes: 1, MaxBoxVCPUs: 2, MaxBoxMemMiB: 4096, MaxBoxDiskGiB: 20, BoxesInUse: 1,
		CostUSD: 0.5, CreditsUSD: 5, RemainingUSD: 4.5, PeriodEnd: "2027-01-01T00:00:00Z", StartsIncl: 10, StartsUsed: 3}
	if got != want {
		t.Fatalf("plan = %+v, want %+v", got, want)
	}
}

func TestFreePlanTemplatesPauseAndRefusals(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/me":
			_, _ = w.Write([]byte(`{"org":{"tier":"free"}}`))
		case r.URL.Path == "/v1/templates":
			_, _ = w.Write([]byte(`{"templates":[{"id":"agent-browser","version":"1","creatable":true,"default":true},` +
				`{"id":"universal","version":"1","creatable":true},{"id":"android","version":"1","creatable":false},{"id":"ci","version":"1","creatable":true}]}`))
		case strings.HasSuffix(r.URL.Path, "/suspend"):
			keys = append(keys, r.Header.Get("Idempotency-Key"))
			_, _ = w.Write([]byte(`{"id":"op","state":"succeeded"}`))
		case strings.HasSuffix(r.URL.Path, "/resume"):
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"rate_limited"}}`))
		default:
			_, _ = w.Write([]byte(`{"id":"a","state":"suspended"}`))
		}
	}))
	defer srv.Close()
	ctx, p := context.Background(), NewInstaBox(srv.URL, "ibk_test")
	list, err := templatesFor(ctx, p)
	if err != nil || len(list) != 3 || !list[0].Available || list[1].Reason != "plan" || list[2].Reason != "not_creatable" {
		t.Fatalf("templates = %+v %v", list, err)
	}
	if err := checkTemplate(ctx, p, "agent-browser@1"); err != nil {
		t.Fatal(err)
	}
	if err := checkTemplate(ctx, p, "universal"); !errors.Is(err, ErrTemplateNotAllowed) {
		t.Fatalf("universal = %v", err)
	}
	if err := checkTemplate(ctx, p, "ci"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ci = %v", err)
	}
	box, err := p.Pause(ctx, "a")
	if err != nil || box.State != "paused" || len(keys) != 1 || keys[0] == "" {
		t.Fatalf("pause = %+v %v keys %v", box, err, keys)
	}
	var pe *ProviderError
	if _, err := p.Resume(ctx, "a"); !errors.As(err, &pe) || !errors.Is(err, ErrRateLimited) || pe.RetryAfter != 30 {
		t.Fatalf("resume = %v", err)
	}
}

package secretrotation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var t0 = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

func TestScheduleStatus(t *testing.T) {
	soon := 7 * 24 * time.Hour
	tests := []struct {
		name     string
		last     time.Time
		updated  time.Time
		interval int
		now      time.Time
		want     string
	}{
		{"unknown basis", time.Time{}, time.Time{}, 30, t0, StatusUnknown},
		{"no interval", t0, t0, 0, t0, StatusUnknown},
		{"fresh", t0, t0, 30, t0.AddDate(0, 0, 1), StatusOK},
		{"inside soon window", t0, t0, 30, t0.AddDate(0, 0, 25), StatusDueSoon},
		{"exactly due", t0, t0, 30, t0.AddDate(0, 0, 30), StatusOverdue},
		{"overdue", t0, t0, 30, t0.AddDate(0, 0, 90), StatusOverdue},
		{"manual edit resets clock", t0.AddDate(0, 0, -100), t0.AddDate(0, 0, -1), 30, t0, StatusOK},
		{"policy rotation newer than value", t0, t0.AddDate(0, 0, -50), 30, t0.AddDate(0, 0, 10), StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			due := NextDue(Basis(tt.last, tt.updated), tt.interval)
			if got := StatusAt(tt.now, due, soon); got != tt.want {
				t.Fatalf("status = %s, want %s", got, tt.want)
			}
		})
	}
}

type fakeStore struct {
	policies map[string]store.SecretRotationPolicy
	saveErr  error
}

func (f *fakeStore) k(s, k string) string { return s + "/" + k }
func (f *fakeStore) GetSecretRotationPolicy(_ context.Context, s, k string) (store.SecretRotationPolicy, error) {
	p, ok := f.policies[f.k(s, k)]
	if !ok {
		return p, store.ErrSecretRotationPolicyNotFound
	}
	return p, nil
}
func (f *fakeStore) ListSecretRotationPolicies(_ context.Context, _ string) ([]store.SecretRotationPolicy, error) {
	var out []store.SecretRotationPolicy
	for _, p := range f.policies {
		out = append(out, p)
	}
	return out, nil
}
func (f *fakeStore) SaveSecretRotationProgress(_ context.Context, p store.SecretRotationPolicy, _ time.Time) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.policies[f.k(p.ServiceName, p.EnvKey)] = p
	return nil
}
func (f *fakeStore) DeleteSecretRotationPolicy(_ context.Context, s, k string) (bool, error) {
	delete(f.policies, f.k(s, k))
	return true, nil
}

type fakeBackend struct {
	apps       map[string]bool // app -> suspended
	values     map[string]string
	locked     map[string]bool
	updated    map[string]time.Time
	restartErr error
	setErr     map[string]error
	restarts   int
}

func (b *fakeBackend) AppState(_ context.Context, app string) (bool, bool, error) {
	s, ok := b.apps[app]
	return ok, s, nil
}
func (b *fakeBackend) Value(_ context.Context, app, key string) (string, error) {
	v, ok := b.values[app+"/"+key]
	if !ok {
		return "", errors.New("missing")
	}
	return v, nil
}
func (b *fakeBackend) SetValue(_ context.Context, app, key, v string) error {
	if err := b.setErr[key]; err != nil {
		return err
	}
	b.values[app+"/"+key] = v
	return nil
}
func (b *fakeBackend) DeleteValue(_ context.Context, app, key string) error {
	delete(b.values, app+"/"+key)
	return nil
}
func (b *fakeBackend) KeyState(_ context.Context, app, key string) (bool, bool, time.Time, error) {
	_, ok := b.values[app+"/"+key]
	return ok, b.locked[app+"/"+key], b.updated[app+"/"+key], nil
}
func (b *fakeBackend) Restart(_ context.Context, _ string) error {
	b.restarts++
	return b.restartErr
}

type fakeAudit struct{ actions []string }

func (a *fakeAudit) Record(_ context.Context, action, app, key, actor string) {
	a.actions = append(a.actions, action+":"+app+"/"+key+":"+actor)
}

func newRig(p store.SecretRotationPolicy) (*Engine, *fakeStore, *fakeBackend, *fakeAudit) {
	st := &fakeStore{policies: map[string]store.SecretRotationPolicy{p.ServiceName + "/" + p.EnvKey: p}}
	be := &fakeBackend{
		apps:    map[string]bool{p.ServiceName: false},
		values:  map[string]string{p.ServiceName + "/" + p.EnvKey: "old-value"},
		locked:  map[string]bool{},
		updated: map[string]time.Time{p.ServiceName + "/" + p.EnvKey: t0.AddDate(0, 0, -40)},
		setErr:  map[string]error{},
	}
	au := &fakeAudit{}
	return &Engine{Store: st, Backend: be, Audit: au, Now: func() time.Time { return t0 }}, st, be, au
}

func basePolicy() store.SecretRotationPolicy {
	return store.SecretRotationPolicy{ServiceName: "web", EnvKey: "JWT_SECRET", IntervalDays: 30, GraceHours: 24, AutoRotate: true, State: store.SecretRotationIdle}
}

func TestRotateHappyPathKeepsPreviousAndAudits(t *testing.T) {
	e, st, be, au := newRig(basePolicy())
	if err := e.Rotate(context.Background(), "web", "JWT_SECRET", "alice"); err != nil {
		t.Fatal(err)
	}
	if be.values["web/JWT_SECRET"] == "old-value" || len(be.values["web/JWT_SECRET"]) != 64 {
		t.Fatalf("value not replaced with a generated one")
	}
	if be.values["web/JWT_SECRET_PREVIOUS"] != "old-value" {
		t.Fatal("previous value not kept for the grace window")
	}
	p := st.policies["web/JWT_SECRET"]
	if p.State != store.SecretRotationIdle || !p.LastRotatedAt.Equal(t0) || !p.PreviousExpiresAt.Equal(t0.Add(24*time.Hour)) {
		t.Fatalf("progress wrong: %+v", p)
	}
	if be.restarts != 1 || len(au.actions) != 1 || au.actions[0] != "secret.rotate:web/JWT_SECRET:alice" {
		t.Fatalf("restarts=%d audit=%v", be.restarts, au.actions)
	}
}

func TestRotateRestartFailureIsRecoverableAndVisible(t *testing.T) {
	e, st, be, au := newRig(basePolicy())
	be.restartErr = errors.New("docker unreachable token=abc")
	err := e.Rotate(context.Background(), "web", "JWT_SECRET", "system")
	if err == nil {
		t.Fatal("expected restart failure")
	}
	p := st.policies["web/JWT_SECRET"]
	if p.State != store.SecretRotationRestartFailed || p.LastError != ReasonRestartFailed {
		t.Fatalf("state = %s / %q", p.State, p.LastError)
	}
	if strings.Contains(p.LastError, "token") {
		t.Fatal("underlying error leaked into persisted state")
	}
	newValue := be.values["web/JWT_SECRET"]
	if newValue == "old-value" || be.values["web/JWT_SECRET_PREVIOUS"] != "old-value" {
		t.Fatal("new value must be stored with the previous kept")
	}
	if got := au.actions[len(au.actions)-1]; !strings.HasPrefix(got, "secret.rotate.restart_failed") {
		t.Fatalf("restart failure not audited: %v", au.actions)
	}

	be.restartErr = nil
	e.Sweep(context.Background())
	p = st.policies["web/JWT_SECRET"]
	if p.State != store.SecretRotationIdle || p.LastError != "" {
		t.Fatalf("not recovered: %+v", p)
	}
	if be.values["web/JWT_SECRET"] != newValue {
		t.Fatal("recovery must retry the restart, not regenerate the value")
	}
}

func TestRotateFailsClosed(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*fakeBackend)
		reason  string
		wantOld bool
	}{
		{"locked", func(b *fakeBackend) { b.locked["web/JWT_SECRET"] = true }, ReasonLocked, true},
		{"missing", func(b *fakeBackend) { delete(b.values, "web/JWT_SECRET") }, ReasonMissing, false},
		{"grace key owned by someone else", func(b *fakeBackend) { b.values["web/JWT_SECRET_PREVIOUS"] = "mine" }, ReasonPreviousInUse, true},
		{"previous write fails", func(b *fakeBackend) { b.setErr["JWT_SECRET_PREVIOUS"] = errors.New("disk") }, ReasonWriteFailed, true},
		{"new write fails", func(b *fakeBackend) { b.setErr["JWT_SECRET"] = errors.New("disk") }, ReasonWriteFailed, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, st, be, _ := newRig(basePolicy())
			tt.mutate(be)
			if err := e.Rotate(context.Background(), "web", "JWT_SECRET", "system"); err == nil {
				t.Fatal("expected failure")
			}
			p := st.policies["web/JWT_SECRET"]
			if p.State != store.SecretRotationFailed || p.LastError != tt.reason {
				t.Fatalf("state=%s reason=%q", p.State, p.LastError)
			}
			if tt.wantOld && be.values["web/JWT_SECRET"] != "old-value" {
				t.Fatal("value changed on a failed rotation")
			}
			if be.restarts != 0 {
				t.Fatal("must not restart after a failed rotation")
			}
			if tt.name == "new write fails" {
				if _, ok := be.values["web/JWT_SECRET_PREVIOUS"]; ok {
					t.Fatal("orphan previous value left behind")
				}
			}
		})
	}
}

func TestRotateRefusesNonAuto(t *testing.T) {
	p := basePolicy()
	p.AutoRotate = false
	e, _, be, _ := newRig(p)
	if err := e.Rotate(context.Background(), "web", "JWT_SECRET", "x"); !errors.Is(err, ErrNotAuto) {
		t.Fatalf("err = %v", err)
	}
	if be.values["web/JWT_SECRET"] != "old-value" {
		t.Fatal("value changed")
	}
}

func TestSweepScheduling(t *testing.T) {
	tests := []struct {
		name      string
		age       int
		auto      bool
		suspended bool
		wantRot   int
		restarts  int
	}{
		{"not due", 10, true, false, 0, 0},
		{"due", 31, true, false, 1, 1},
		{"due but not auto", 31, false, false, 0, 0},
		{"due, app stopped, no restart", 31, true, true, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := basePolicy()
			p.AutoRotate = tt.auto
			e, _, be, _ := newRig(p)
			be.updated["web/JWT_SECRET"] = t0.AddDate(0, 0, -tt.age)
			be.apps["web"] = tt.suspended
			if got := e.Sweep(context.Background()); got != tt.wantRot {
				t.Fatalf("rotated = %d, want %d", got, tt.wantRot)
			}
			if be.restarts != tt.restarts {
				t.Fatalf("restarts = %d, want %d", be.restarts, tt.restarts)
			}
		})
	}
}

func TestSweepExpiresGraceAndDropsDeletedApps(t *testing.T) {
	p := basePolicy()
	p.PreviousExpiresAt = t0.Add(-time.Minute)
	e, st, be, au := newRig(p)
	be.values["web/JWT_SECRET_PREVIOUS"] = "old"
	be.updated["web/JWT_SECRET"] = t0
	e.Sweep(context.Background())
	if _, ok := be.values["web/JWT_SECRET_PREVIOUS"]; ok {
		t.Fatal("previous value survived its grace window")
	}
	if !st.policies["web/JWT_SECRET"].PreviousExpiresAt.IsZero() {
		t.Fatal("expiry not cleared")
	}
	if len(au.actions) != 1 || !strings.HasPrefix(au.actions[0], "secret.rotate.grace_expired") {
		t.Fatalf("audit = %v", au.actions)
	}

	delete(be.apps, "web")
	e.Sweep(context.Background())
	if len(st.policies) != 0 {
		t.Fatal("policy of a deleted app not dropped")
	}
}

func TestSweepDoesNotRetryFailedState(t *testing.T) {
	p := basePolicy()
	p.State = store.SecretRotationFailed
	p.LastError = ReasonLocked
	e, _, be, _ := newRig(p)
	be.updated["web/JWT_SECRET"] = t0.AddDate(0, 0, -90)
	if got := e.Sweep(context.Background()); got != 0 {
		t.Fatalf("rotated %d from failed state", got)
	}
}

func TestRotateValueSetsSuppliedValueWithoutRestartAndExpiresGrace(t *testing.T) {
	p := basePolicy()
	p.AutoRotate = false
	e, st, be, au := newRig(p)
	if err := e.RotateValue(context.Background(), "web", "JWT_SECRET", "supplied-next", "alice"); err != nil {
		t.Fatal(err)
	}
	if be.values["web/JWT_SECRET"] != "supplied-next" || be.values["web/JWT_SECRET_PREVIOUS"] != "old-value" {
		t.Fatal("supplied value not stored with the previous kept")
	}
	if be.restarts != 0 {
		t.Fatalf("restarts = %d, want 0 so the caller can offer a redeploy", be.restarts)
	}
	got := st.policies["web/JWT_SECRET"]
	if got.State != store.SecretRotationIdle || !got.PreviousExpiresAt.Equal(t0.Add(24*time.Hour)) {
		t.Fatalf("progress wrong: %+v", got)
	}
	if len(au.actions) != 1 || au.actions[0] != "secret.rotate:web/JWT_SECRET:alice" {
		t.Fatalf("audit = %v", au.actions)
	}

	e.Now = func() time.Time { return t0.Add(23 * time.Hour) }
	e.Sweep(context.Background())
	if _, ok := be.values["web/JWT_SECRET_PREVIOUS"]; !ok {
		t.Fatal("previous value dropped inside the grace window")
	}
	e.Now = func() time.Time { return t0.Add(25 * time.Hour) }
	e.Sweep(context.Background())
	if _, ok := be.values["web/JWT_SECRET_PREVIOUS"]; ok {
		t.Fatal("previous value kept past the grace window")
	}
	if last := au.actions[len(au.actions)-1]; !strings.HasPrefix(last, ActionGraceExpired) {
		t.Fatalf("grace expiry not audited: %v", au.actions)
	}
}

func TestRotateValueSameValue(t *testing.T) {
	ctx := context.Background()
	e, st, be, au := newRig(basePolicy())
	if err := e.RotateValue(ctx, "web", "JWT_SECRET", "old-value", "alice"); !errors.Is(err, ErrSameValue) {
		t.Fatalf("same value = %v", err)
	}
	if _, kept := be.values["web/JWT_SECRET_PREVIOUS"]; kept || st.policies["web/JWT_SECRET"].State == store.SecretRotationFailed || len(au.actions) != 1 {
		t.Fatalf("a refused value must only be audited: %v", au.actions)
	}
	be.locked["web/JWT_SECRET"] = true
	right := e.RotateValue(ctx, "web", "JWT_SECRET", "old-value", "alice")
	wrong := e.RotateValue(ctx, "web", "JWT_SECRET", "a-guess", "alice")
	if right == nil || wrong == nil || right.Error() != wrong.Error() || errors.Is(right, ErrSameValue) {
		t.Fatalf("a locked secret tells guesses apart: %v / %v", right, wrong)
	}
}

func TestRotateValueGeneratesWhenEmpty(t *testing.T) {
	p := basePolicy()
	p.AutoRotate = false
	e, _, be, _ := newRig(p)
	if err := e.RotateValue(context.Background(), "web", "JWT_SECRET", "", "alice"); err != nil {
		t.Fatal(err)
	}
	if v := be.values["web/JWT_SECRET"]; v == "old-value" || len(v) != 64 {
		t.Fatal("expected a generated value")
	}
}

type sharedBackend struct {
	*fakeBackend
	consumers []string
	failOn    string
	restarted []string
}

func (b *sharedBackend) Consumers(_ context.Context, _ string) ([]string, error) {
	return b.consumers, nil
}

func (b *sharedBackend) Restart(_ context.Context, app string) error {
	b.restarted = append(b.restarted, app)
	if app == b.failOn {
		return errors.New("unhealthy")
	}
	return nil
}

func TestSharedRotationStopsAtFirstFailedConsumer(t *testing.T) {
	scope := SharedPrefix + "project:p1"
	p := store.SecretRotationPolicy{ServiceName: scope, EnvKey: "DB_PASS", IntervalDays: 30, AutoRotate: true, State: store.SecretRotationIdle}
	e, st, fb, _ := newRig(p)
	fb.apps = map[string]bool{"a": false, "b": false, "c": false}
	sb := &sharedBackend{fakeBackend: fb, consumers: []string{"a", "b", "c"}, failOn: "b"}
	e.Backend = sb

	if err := e.Rotate(context.Background(), scope, "DB_PASS", "alice"); err == nil {
		t.Fatal("expected restart failure")
	}
	if got := strings.Join(sb.restarted, ","); got != "a,b" {
		t.Fatalf("restarted %q, the third app must not be touched", got)
	}
	if got := st.policies[scope+"/DB_PASS"]; got.State != store.SecretRotationRestartFailed {
		t.Fatalf("state = %s", got.State)
	}
	newVal := fb.values[scope+"/DB_PASS"]
	sb.failOn = ""
	e.Sweep(context.Background())
	if fb.values[scope+"/DB_PASS"] != newVal {
		t.Fatal("retry must not generate a second value")
	}
	if got := st.policies[scope+"/DB_PASS"]; got.State != store.SecretRotationIdle {
		t.Fatalf("not recovered: %s", got.State)
	}
}

type trackedBackend struct {
	*sharedBackend
	done map[string]bool
}

func (b *trackedBackend) Restart(ctx context.Context, app string) error {
	if err := b.sharedBackend.Restart(ctx, app); err != nil {
		return err
	}
	b.done[app] = true
	return nil
}

func (b *trackedBackend) RestartedSince(_ context.Context, app string, _ time.Time) (bool, error) {
	return b.done[app], nil
}

func TestSharedRetryRestartsOnlyUnfinishedConsumers(t *testing.T) {
	scope := SharedPrefix + "project:p1"
	p := store.SecretRotationPolicy{ServiceName: scope, EnvKey: "DB_PASS", IntervalDays: 30, State: store.SecretRotationIdle}
	e, st, fb, _ := newRig(p)
	fb.apps = map[string]bool{"a": false, "b": false, "c": false}
	tb := &trackedBackend{sharedBackend: &sharedBackend{fakeBackend: fb, consumers: []string{"a", "b", "c"}, failOn: "b"}, done: map[string]bool{}}
	e.Backend = tb

	if _, err := e.RotateNow(context.Background(), scope, "DB_PASS", "", "alice"); err == nil {
		t.Fatal("expected restart failure")
	}
	newVal := fb.values[scope+"/DB_PASS"]
	tb.failOn = ""
	tb.restarted = nil
	if _, err := e.RotateNow(context.Background(), scope, "DB_PASS", "", "alice"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tb.restarted, ","); got != "b,c" {
		t.Fatalf("retry restarted %q, want only b,c", got)
	}
	if fb.values[scope+"/DB_PASS"] != newVal {
		t.Fatal("retry must keep the value already written")
	}
	if st.policies[scope+"/DB_PASS"].State != store.SecretRotationIdle {
		t.Fatalf("state = %s", st.policies[scope+"/DB_PASS"].State)
	}
}

func TestSharedRotationBatchAuditsEachApp(t *testing.T) {
	scope := SharedPrefix + "project:p1"
	p := store.SecretRotationPolicy{ServiceName: scope, EnvKey: "DB_PASS", IntervalDays: 30, State: store.SecretRotationIdle}
	e, st, fb, au := newRig(p)
	fb.apps = map[string]bool{"a": false, "b": false, "c": false}
	tb := &trackedBackend{sharedBackend: &sharedBackend{fakeBackend: fb, consumers: []string{"a", "b", "c"}}, done: map[string]bool{}}
	e.Backend = tb
	e.ConsumerBatch = func(context.Context) int { return 2 }

	if _, err := e.RotateNow(context.Background(), scope, "DB_PASS", "", "alice"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tb.restarted, ","); got != "a,b" {
		t.Fatalf("first run restarted %q, want a,b", got)
	}
	if st.policies[scope+"/DB_PASS"].State != store.SecretRotationPending {
		t.Fatalf("state = %s, want pending", st.policies[scope+"/DB_PASS"].State)
	}
	if _, err := e.RotateNow(context.Background(), scope, "DB_PASS", "", "alice"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tb.restarted, ","); got != "a,b,c" {
		t.Fatalf("restarted %q, want a,b,c", got)
	}
	n := 0
	for _, a := range au.actions {
		if strings.HasPrefix(a, ActionRotateConsumer+":") {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("consumer audit entries = %d, want 3: %v", n, au.actions)
	}
}

func TestSharedRotationFailureNamesUpdatedApps(t *testing.T) {
	scope := SharedPrefix + "project:p1"
	p := store.SecretRotationPolicy{ServiceName: scope, EnvKey: "DB_PASS", IntervalDays: 30, State: store.SecretRotationIdle}
	e, _, fb, au := newRig(p)
	fb.apps = map[string]bool{"a": false, "b": false}
	e.Backend = &sharedBackend{fakeBackend: fb, consumers: []string{"a", "b"}, failOn: "b"}
	_, err := e.RotateNow(context.Background(), scope, "DB_PASS", "", "alice")
	if err == nil || !strings.Contains(err.Error(), "b failed, apps updated so far: [a]") {
		t.Fatalf("error = %v", err)
	}
	found := false
	for _, a := range au.actions {
		found = found || strings.HasPrefix(a, ActionRotateConsumerFailed+":b/")
	}
	if !found {
		t.Fatalf("no failed-consumer audit: %v", au.actions)
	}
}

type lockedBackend struct {
	*sharedBackend
	held map[string]error // app -> lookup error, nil means protected
}

func (b *lockedBackend) HoldIfLocked(_ context.Context, app, _ string) (bool, error) {
	err, ok := b.held[app]
	return ok && err == nil, err
}

func TestSweepLeavesProtectedAppDue(t *testing.T) {
	for name, lookup := range map[string]error{"protected": nil, "unreadable": errors.New("disk gone")} {
		for _, state := range []string{store.SecretRotationIdle, store.SecretRotationRestartFailed} {
			t.Run(name+" "+state, func(t *testing.T) {
				p := basePolicy()
				p.State, p.PreviousExpiresAt = state, t0.Add(-time.Minute)
				e, st, fb, au := newRig(p)
				fb.values["web/JWT_SECRET_PREVIOUS"] = "older"
				lb := &lockedBackend{&sharedBackend{fakeBackend: fb}, map[string]error{"web": lookup}}
				e.Backend = lb
				if n := e.Sweep(context.Background()); n != 0 || len(lb.restarted) != 0 || len(au.actions) != 0 {
					t.Fatalf("rotated=%d restarted=%v audit=%v, want nothing", n, lb.restarted, au.actions)
				}
				if fb.values["web/JWT_SECRET"] != "old-value" || fb.values["web/JWT_SECRET_PREVIOUS"] != "older" || st.policies["web/JWT_SECRET"] != p {
					t.Fatalf("protected app changed: %+v", st.policies)
				}
				delete(lb.held, "web")
				e.Sweep(context.Background())
				if len(lb.restarted) != 1 {
					t.Fatalf("restarts after the unprotect = %v, want 1", lb.restarted)
				}
			})
		}
	}
}

func TestSharedRotationWaitsForProtectedConsumer(t *testing.T) {
	scope := SharedPrefix + "project:p1"
	p := store.SecretRotationPolicy{ServiceName: scope, EnvKey: "DB_PASS", IntervalDays: 30, AutoRotate: true, State: store.SecretRotationIdle}
	e, st, fb, _ := newRig(p)
	fb.apps = map[string]bool{"a": false, "b": false}
	lb := &lockedBackend{&sharedBackend{fakeBackend: fb, consumers: []string{"a", "b"}}, map[string]error{"a": nil}}
	e.Backend = lb
	if n := e.Sweep(context.Background()); n != 0 || fb.values[scope+"/DB_PASS"] != "old-value" {
		t.Fatalf("sweep rotated %d shared values of a protected app", n)
	}
	// A person may rotate the shared value; the protected app is restarted only once it is open.
	if err := e.Rotate(context.Background(), scope, "DB_PASS", "alice"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(lb.restarted, ","); got != "b" || st.policies[scope+"/DB_PASS"].State != store.SecretRotationPending {
		t.Fatalf("restarted %q, state %s", got, st.policies[scope+"/DB_PASS"].State)
	}
	delete(lb.held, "a")
	e.Sweep(context.Background())
	if !strings.Contains(strings.Join(lb.restarted, ","), "a") || st.policies[scope+"/DB_PASS"].State != store.SecretRotationIdle {
		t.Fatalf("after the unprotect: restarted %v, state %s", lb.restarted, st.policies[scope+"/DB_PASS"].State)
	}
}

// clockBackend records restart times, so a later rotation finds every earlier restart too old.
type clockBackend struct {
	*lockedBackend
	now time.Time
	at  map[string]time.Time
}

func (b *clockBackend) Restart(ctx context.Context, app string) error {
	b.now = b.now.Add(time.Second)
	if err := b.lockedBackend.Restart(ctx, app); err != nil {
		return err
	}
	b.at[app] = b.now
	return nil
}

func (b *clockBackend) RestartedSince(_ context.Context, app string, since time.Time) (bool, error) {
	at, ok := b.at[app]
	return ok && !at.Before(since), nil
}

func newClockRig(scope string) (*Engine, *fakeStore, *clockBackend) {
	e, st, fb, _ := newRig(store.SecretRotationPolicy{ServiceName: scope, EnvKey: "DB_PASS", IntervalDays: 30, GraceHours: 24, State: store.SecretRotationIdle})
	fb.apps = map[string]bool{"a": false, "b": false}
	cb := &clockBackend{
		lockedBackend: &lockedBackend{&sharedBackend{fakeBackend: fb, consumers: []string{"a", "b"}}, map[string]error{}},
		now:           t0, at: map[string]time.Time{},
	}
	e.Backend = cb
	e.Now = func() time.Time { cb.now = cb.now.Add(time.Second); return cb.now }
	return e, st, cb
}

func TestSharedRotateTwiceWithProtectedApp(t *testing.T) {
	scope, ctx := SharedPrefix+"project:p1", context.Background()
	e, st, cb := newClockRig(scope)
	cb.held["a"] = nil
	for i, v := range []string{"second-value", "third-value"} {
		out, err := e.RotateNow(ctx, scope, "DB_PASS", v, "alice")
		if err != nil || out.RestartsOnly || strings.Join(out.Held, ",") != "a" {
			t.Fatalf("rotate %d = %+v, %v", i, out, err)
		}
		if cb.values[scope+"/DB_PASS"] != v || strings.Join(cb.restarted, ",") != strings.Repeat("b,", i)+"b" {
			t.Fatalf("rotate %d stored %q, restarted %v", i, cb.values[scope+"/DB_PASS"], cb.restarted)
		}
	}
	if got := cb.values[scope+"/DB_PASS_PREVIOUS"]; got != "second-value" {
		t.Fatalf("previous copy = %q", got)
	}

	// A refused rotation keeps the wait, or the protected app would never restart.
	cb.locked[scope+"/DB_PASS"] = true
	var conflict *ConflictError
	if _, err := e.RotateNow(ctx, scope, "DB_PASS", "fourth-value", "alice"); !errors.As(err, &conflict) || conflict.Reason != ReasonLocked {
		t.Fatalf("rotate of a locked secret = %v", err)
	}
	cb.locked[scope+"/DB_PASS"] = false
	delete(cb.held, "a")
	e.Sweep(ctx)
	if got := strings.Join(cb.restarted, ","); got != "b,b,a" || st.policies[scope+"/DB_PASS"].State != store.SecretRotationIdle {
		t.Fatalf("after the unprotect: restarted %q, state %s", got, st.policies[scope+"/DB_PASS"].State)
	}
}

func TestSharedRotateNeverDropsASuppliedValue(t *testing.T) {
	scope, ctx := SharedPrefix+"project:p1", context.Background()
	e, _, cb := newClockRig(scope)
	cb.held["a"], cb.failOn = nil, "b"
	if _, err := e.RotateNow(ctx, scope, "DB_PASS", "second-value", "alice"); err == nil {
		t.Fatal("expected a restart failure")
	}
	var conflict *ConflictError
	if _, err := e.RotateNow(ctx, scope, "DB_PASS", "third-value", "alice"); !errors.As(err, &conflict) || strings.Join(conflict.Apps, ",") != "b" {
		t.Fatalf("supplied value with an unfinished restart = %v", err)
	}
	if got := cb.values[scope+"/DB_PASS"]; got != "second-value" {
		t.Fatalf("stored value = %q", got)
	}
	cb.failOn = ""
	// Repeating the first call is a retry: its value is the stored one.
	if out, err := e.RotateNow(ctx, scope, "DB_PASS", "second-value", "alice"); err != nil || !out.RestartsOnly || strings.Join(out.Held, ",") != "a" {
		t.Fatalf("repeat call = %+v, %v", out, err)
	}
	if out, err := e.RotateNow(ctx, scope, "DB_PASS", "third-value", "alice"); err != nil || out.RestartsOnly || cb.values[scope+"/DB_PASS"] != "third-value" {
		t.Fatalf("rotate after the retry = %+v, %v", out, err)
	}
}

// releasingBackend records the values handed to the released settings.
type releasingBackend struct {
	*fakeBackend
	applied []string
}

func (b *releasingBackend) ApplyRotated(_ context.Context, app, _, key, value string, _ bool) error {
	b.applied = append(b.applied, app+"/"+key+"="+value)
	return nil
}

func TestRotationNeverReleasesAHandEdit(t *testing.T) {
	e, st, be, _ := newRig(basePolicy())
	rb := &releasingBackend{fakeBackend: be}
	e.Backend = rb
	ctx := context.Background()
	if err := e.Rotate(ctx, "web", "JWT_SECRET", "alice"); err != nil {
		t.Fatal(err)
	}
	if len(rb.applied) != 1 || rb.applied[0] != "web/JWT_SECRET="+be.values["web/JWT_SECRET"] {
		t.Fatalf("the rotated value was handed over %d times, want once", len(rb.applied))
	}
	be.values["web/JWT_SECRET"], be.updated["web/JWT_SECRET"] = "typed-later", t0.Add(time.Hour)
	if err := e.ReleaseRotated(ctx, "web", "JWT_SECRET"); err != nil {
		t.Fatal(err)
	}
	e.Now = func() time.Time { return t0.Add(25 * time.Hour) }
	e.Sweep(ctx)
	if !st.policies["web/JWT_SECRET"].PreviousExpiresAt.IsZero() || len(rb.applied) != 1 {
		t.Errorf("handed over %d values, want the later edit left waiting", len(rb.applied))
	}
}

type pickyBackend struct {
	*sharedBackend
	unreadable string
}

func (b *pickyBackend) ApplyRotated(_ context.Context, app, _, _, _ string, _ bool) error {
	if app == b.unreadable {
		return store.ErrReleasedSettingsUnreadable
	}
	return nil
}

func TestSharedRotationGoesOnPastAnUnreadableCopy(t *testing.T) {
	for _, suspended := range []bool{false, true} {
		scope := SharedPrefix + "project:p1"
		p := store.SecretRotationPolicy{ServiceName: scope, EnvKey: "DB_PASS", IntervalDays: 30, State: store.SecretRotationIdle}
		e, st, fb, _ := newRig(p)
		fb.apps = map[string]bool{"a": false, "b": suspended, "c": false}
		pb := &pickyBackend{&sharedBackend{fakeBackend: fb, consumers: []string{"a", "b", "c"}}, "b"}
		e.Backend = pb
		_, err := e.RotateNow(context.Background(), scope, "DB_PASS", "", "alice")
		var missed *NotAppliedError
		if !errors.As(err, &missed) || strings.Join(missed.Apps, ",") != "b" || strings.Join(pb.restarted, ",") != "a,c" {
			t.Fatalf("error = %v, restarted %v, want a and c restarted and b named", err, pb.restarted)
		}
		if got := st.policies[scope+"/DB_PASS"].State; got != store.SecretRotationRestartFailed {
			t.Errorf("state = %s, want it left open for a retry", got)
		}
		pb.unreadable = ""
		e.Sweep(context.Background())
		if got := st.policies[scope+"/DB_PASS"].State; got != store.SecretRotationIdle {
			t.Errorf("state after the copy is readable again = %s", got)
		}
	}
}

func TestSharedGraceExpiresPastAnUnreadableCopy(t *testing.T) {
	scope := SharedPrefix + "project:p1"
	p := store.SecretRotationPolicy{ServiceName: scope, EnvKey: "DB_PASS", IntervalDays: 30, GraceHours: 24, State: store.SecretRotationIdle}
	e, st, fb, au := newRig(p)
	fb.apps = map[string]bool{"a": false, "b": false}
	fb.values[scope+"/DB_PASS"] = "old"
	e.Backend = &pickyBackend{&sharedBackend{fakeBackend: fb, consumers: []string{"a", "b"}}, "b"}
	ctx := context.Background()
	if _, err := e.RotateNow(ctx, scope, "DB_PASS", "", "alice"); err == nil {
		t.Fatal("the skipped app was not reported")
	}
	previous := scope + "/" + PreviousKey("DB_PASS")
	expires := st.policies[scope+"/DB_PASS"].PreviousExpiresAt
	e.Sweep(ctx)
	if fb.values[previous] == "" || expires.IsZero() {
		t.Fatalf("previous value kept = %v, expiry %v, want it usable during the grace window", fb.values[previous] != "", expires)
	}
	e.Now = func() time.Time { return expires.Add(time.Minute) }
	e.Sweep(ctx)
	e.Sweep(ctx)
	got := st.policies[scope+"/DB_PASS"]
	if fb.values[previous] != "" || !got.PreviousExpiresAt.IsZero() || got.State != store.SecretRotationRestartFailed {
		t.Errorf("after the grace window: expiry %v, state %s, want it expired and still open", got.PreviousExpiresAt, got.State)
	}
	for _, action := range []string{ActionRotateConsumerFailed, ActionRestartFailed, ActionGraceExpired} {
		n := 0
		for _, a := range au.actions {
			if strings.Contains(a, action) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s audited %d times, want once", action, n)
		}
	}
}

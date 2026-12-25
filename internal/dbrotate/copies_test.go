package dbrotate

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestLinkForm(t *testing.T) {
	t.Parallel()
	const pw = "p@ss/w0rd-long"
	form := LinkForm{Scheme: "postgres", User: "main", Path: "/main", Hosts: []string{"db-main"}, Port: "5432"}
	pooled := form
	pooled.PoolerPort, pooled.DirectField = "6432", "direct_url"
	for name, tc := range map[string]struct {
		form  LinkForm
		value string
		holds bool
		field string
	}{
		"plain password":           {form, pw, true, "password"},
		"encoded address":          {form, "postgres://main:p%40ss%2Fw0rd-long@db-main:5432/main", true, "url"},
		"lower case encoding":      {form, "postgres://main:p%40ss%2fw0rd-long@db-main/main", true, "url"},
		"other database user":      {form, "postgres://reader:other-password@db-main:5432/main", false, ""},
		"extra options":            {form, "postgres://main:p%40ss%2Fw0rd-long@db-main:5432/main?schema=x", true, ""},
		"another scheme":           {form, "postgresql://main:p%40ss%2Fw0rd-long@db-main:5432/main", true, ""},
		"unknown host":             {form, "postgres://main:p%40ss%2Fw0rd-long@db.example.com:5432/main", true, ""},
		"driver string":            {form, "host=db-main password=" + pw + " load=100%", true, ""},
		"pooler address":           {pooled, "postgres://main:p%40ss%2Fw0rd-long@db-main:6432/main", true, "url"},
		"direct while pooled":      {pooled, "postgres://main:p%40ss%2Fw0rd-long@db-main:5432/main", true, "direct_url"},
		"nothing in common at all": {form, "hello", false, ""},
	} {
		if got := tc.form.HoldsPassword(tc.value, pw, false); got != tc.holds {
			t.Errorf("%s: HoldsPassword = %v, want %v", name, got, tc.holds)
		}
		if got := tc.form.Field(tc.value, pw); got != tc.field {
			t.Errorf("%s: Field = %q, want %q", name, got, tc.field)
		}
	}
	if form.HoldsPassword("admin", "admin", true) || !form.HoldsPassword("postgres://main:admin@db-main/main", "admin", true) {
		t.Error("a weak password must count only inside an address of its own database")
	}
}

type fakeGate struct {
	reason string
	err    error
	during func()
}

func (f *fakeGate) Hold(context.Context, string) (string, error) {
	if f.during != nil {
		f.during()
	}
	return f.reason, f.err
}

func TestScheduleWaitsForCopiesThenRuns(t *testing.T) {
	r := newRig(t, store.EngineMySQL)
	ctx := context.Background()
	gate := &fakeGate{reason: ReasonCopies}
	r.svc.Gate = gate
	if err := r.svc.SetInterval(ctx, dbName, 30, "alice"); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.AddDate(0, 0, 31)
	check := func(want string) {
		t.Helper()
		if got := r.svc.Sweep(ctx); got != 0 || r.engine.setCalls != 0 {
			t.Fatalf("Sweep() rotated %d while it must wait", got)
		}
		if rec, _ := r.store.GetDatabasePasswordRotation(ctx, dbName); Waiting(rec) != want {
			t.Fatalf("Waiting() = %q, want %q", Waiting(rec), want)
		}
	}
	check(ReasonCopies)
	gate.err = errors.New("store unavailable")
	check(ReasonCopyCheck)
	gate.reason, gate.err = "", nil
	if got := r.svc.Sweep(ctx); got != 1 {
		t.Fatalf("Sweep() rotated %d, want 1 once no copy is left", got)
	}
	if rec, _ := r.store.GetDatabasePasswordRotation(ctx, dbName); Waiting(rec) != "" {
		t.Errorf("still waiting after the rotation: %+v", rec)
	}
}

// crashingApps stops the process between the switched credential and the end of the restarts.
type crashingApps struct{ *fakeApps }

func (c crashingApps) Restart(context.Context, string) []string { panic("control plane stopped") }

func TestCrashBeforeRestartIsResumed(t *testing.T) {
	r := newRig(t, store.EngineMySQL)
	ctx := context.Background()
	r.svc.Apps = crashingApps{r.apps}
	func() {
		defer func() { _ = recover() }()
		_, _ = r.svc.Rotate(ctx, dbName, "alice")
	}()
	r.svc.Apps = r.apps
	r.svc.Sweep(ctx)
	rec, _ := r.store.GetDatabasePasswordRotation(ctx, dbName)
	if r.apps.restarts != 1 || rec.State != store.DBPasswordRotationIdle || r.secrets.vals[dbName+"/mysql_password"] != r.engine.password {
		t.Errorf("restarts = %d, record = %+v, want the next pass to finish the restarts", r.apps.restarts, rec)
	}
}

func TestWaitLeavesARunningRotationAlone(t *testing.T) {
	r := newRig(t, store.EngineMySQL)
	ctx := context.Background()
	if err := r.svc.SetInterval(ctx, dbName, 30, "alice"); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.AddDate(0, 0, 31)
	r.svc.Gate = &fakeGate{reason: ReasonCopies, during: func() {
		r.svc.mark(ctx, dbName, store.DBPasswordRotationPending, "")
	}}
	r.svc.Sweep(ctx)
	if rec, _ := r.store.GetDatabasePasswordRotation(ctx, dbName); rec.State != store.DBPasswordRotationPending || rec.LastError != "" {
		t.Errorf("record = %+v, want the rotation that started during the check untouched", rec)
	}
}

func TestStagedPasswordIsSettledWhateverTheState(t *testing.T) {
	r := newRig(t, store.EngineMySQL)
	r.secrets.vals[dbName+"/mysql_password_pending"] = "staged-pw"
	r.engine.password = "staged-pw"
	if _, err := r.svc.Rotate(context.Background(), dbName, "alice"); err != nil {
		t.Fatal(err)
	}
	if got := r.secrets.vals[dbName+"/mysql_password"]; got != "staged-pw" || r.engine.password != got {
		t.Errorf("stored = %q, engine = %q, want the staged password kept", got, r.engine.password)
	}
}

// slowExec holds back password changes until the deadline.
type slowExec struct {
	*fakeEngine
	slow bool
}

func (s *slowExec) ExecWithInput(ctx context.Context, id string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	raw, _ := io.ReadAll(stdin)
	if s.slow && strings.Contains(string(raw), "ALTER USER") {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return s.fakeEngine.ExecWithInput(ctx, id, cmd, strings.NewReader(string(raw)))
}

func TestTimedOutChangeSettlesOnTheNewPassword(t *testing.T) {
	r := newRig(t, store.EngineMySQL)
	ctx := context.Background()
	ex := &slowExec{fakeEngine: r.engine, slow: true}
	r.svc.Target = fakeTarget{ex: ex}
	limit := 100 * time.Millisecond
	r.svc.CommandTimeout = func(context.Context) time.Duration { return limit }
	if _, err := r.svc.Rotate(ctx, dbName, "alice"); !errors.Is(err, ErrPending) {
		t.Fatalf("Rotate() = %v, want ErrPending", err)
	}
	staged := r.secrets.vals[dbName+"/mysql_password_pending"]
	if rec, _ := r.store.GetDatabasePasswordRotation(ctx, dbName); staged == "" || rec.State != store.DBPasswordRotationPending || rec.LastError != ReasonTimedOut {
		t.Fatalf("staged kept = %v, record = %+v", staged != "", rec)
	}
	ex.slow, limit = false, time.Minute
	r.svc.Sweep(ctx)
	if r.engine.password != staged || r.secrets.vals[dbName+"/mysql_password"] != staged {
		t.Error("a change that can still land must settle on the new password, not on the old one")
	}
}

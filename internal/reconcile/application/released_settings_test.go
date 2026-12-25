package application

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type releasedRig struct {
	db *store.DB
	sm *secrets.Manager
	rt *fakeRuntime
	c  *Controller
}

// newReleasedRig brings web live with A=1 and TOKEN=old, then saves A=2, B=new and TOKEN=new without a deploy.
func newReleasedRig(t *testing.T, needsApproval, keepCopy bool) releasedRig {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	sm := secrets.NewManager(db, mk)
	r := releasedRig{db: db, sm: sm, rt: newFakeRuntime(0)}
	opts := []Option{WithSecretResolver(ReleasedSecrets{Inner: sm}), WithAppliedConfigRecorder(db)}
	if keepCopy {
		opts = append(opts, WithReleasedSettings(db, sm, func(context.Context, string) (bool, error) { return needsApproval, nil }))
	}
	r.c = New("web", db, r.rt, opts...)
	r.save(t, "old", map[string]string{"A": "1"})
	r.reconcile(t)
	r.save(t, "new", map[string]string{"A": "2", "B": "new"})
	return r
}

func (r releasedRig) save(t *testing.T, token string, env map[string]string) {
	t.Helper()
	ctx := context.Background()
	if err := r.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Env: env, SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.sm.SetValue(ctx, "web", "TOKEN", token); err != nil {
		t.Fatal(err)
	}
}

func (r releasedRig) reconcile(t *testing.T) {
	t.Helper()
	if _, err := r.c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (r releasedRig) loseContainer() {
	r.rt.mu.Lock()
	defer r.rt.mu.Unlock()
	clear(r.rt.containers)
	r.rt.lastCreateEnv = nil
}

func (r releasedRig) stopContainer(name string) {
	r.rt.mu.Lock()
	defer r.rt.mu.Unlock()
	r.rt.containers[name].Running = false
}

// breakCopy makes the live copy unreadable and returns it as it was.
func (r releasedRig) breakCopy(t *testing.T) store.ReleasedRecord {
	t.Helper()
	ctx := context.Background()
	rec, err := r.db.GetReleasedRecord(ctx, "web")
	if err != nil || rec == nil {
		t.Fatalf("no copy after going live: %v", err)
	}
	if err := r.db.ReplaceReleasedSealed(ctx, "web", rec.Sealed, []byte("broken")); err != nil {
		t.Fatal(err)
	}
	return *rec
}

func TestLostContainerComesBackWithReleasedSettings(t *testing.T) {
	released := map[string]string{"A": "1", "B": "", "TOKEN": "old"}
	saved := map[string]string{"A": "2", "B": "new", "TOKEN": "new"}
	for _, tc := range []struct {
		name               string
		approval, keepCopy bool
		want               map[string]string
	}{
		{"approval needed", true, true, released},
		{"unprotected applies what is saved", false, true, saved},
		{"no copy applies what is saved", true, false, saved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newReleasedRig(t, tc.approval, tc.keepCopy)
			r.loseContainer()
			r.reconcile(t)
			got := map[string]string{}
			for k := range tc.want {
				got[k] = r.rt.lastCreateEnv[k]
			}
			if !maps.Equal(got, tc.want) {
				t.Errorf("recreated with %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReleaseAppliesSavedSettingsAndRenewsCopy(t *testing.T) {
	r := newReleasedRig(t, true, true)
	ctx := context.Background()
	if err := r.db.RestartService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	r.reconcile(t)
	if got := r.rt.lastCreateEnv["TOKEN"]; got != "new" {
		t.Fatalf("a release ran with TOKEN=%q, want the saved value", got)
	}
	r.save(t, "newer", map[string]string{"A": "3"})
	r.loseContainer()
	r.reconcile(t)
	if e := r.rt.lastCreateEnv; e["TOKEN"] != "new" || e["A"] != "2" {
		t.Errorf("recreated with TOKEN=%q A=%q, want the second release", e["TOKEN"], e["A"])
	}
}

func TestUnreadableReleasedSettingsKeepAppDown(t *testing.T) {
	r := newReleasedRig(t, true, true)
	ctx := context.Background()
	rec := r.breakCopy(t)
	if bytes.Contains(rec.Sealed, []byte("TOKEN")) {
		t.Fatal("the copy is stored in the clear")
	}
	r.loseContainer()
	res, err := r.c.Reconcile(ctx)
	if !errors.Is(err, ErrReleasedSettingsUnreadable) || conditionOf(t, res).Reason != ReasonReleasedSettingsUnreadable {
		t.Errorf("result = %+v, %v, want the unreadable reason", res, err)
	}
	if r.rt.count() != 0 {
		t.Errorf("a container was created with env %v", r.rt.lastCreateEnv)
	}
}

func TestRedeployThenEditThenLostContainer(t *testing.T) {
	r := newReleasedRig(t, true, true)
	ctx := context.Background()
	svc, err := r.db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	// A deploy of another image that never came up, then a rollback, then a redeploy of the same image.
	for _, image := range []string{"img:v2", "img:v1", "img:v1"} {
		svc.Image = image
		if err := r.db.SaveDesiredServiceOrdered(ctx, *svc, store.DeployOrder{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	r.save(t, "newest", map[string]string{"A": "3"})
	r.loseContainer()
	r.reconcile(t)
	if e := r.rt.lastCreateEnv; e["A"] != "1" || e["TOKEN"] != "old" {
		t.Errorf("recreated with A=%q TOKEN=%q, want the released settings", e["A"], e["TOKEN"])
	}
}

func TestCopySurvivesControlPlaneRestartBeforeReady(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	sm := secrets.NewManager(db, mk)
	// Longer than the readiness budget, so the first attempt fails.
	srv := healthyAfter(300 * time.Millisecond)
	defer srv.Close()
	rt := newFakeRuntime(serverPort(t, srv))
	desired := requeueDesired("img:v2", 100*time.Millisecond)
	desired.Port = 8080
	if err := db.SaveDesiredService(ctx, *desired); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		// A new controller and tracker per pass is what a control plane restart leaves.
		c := New("web", db, rt, WithReadinessRequeue(NewPendingReadiness(), requeueDelay), WithSecretResolver(ReleasedSecrets{Inner: sm}),
			WithAppliedConfigRecorder(db), WithReleasedSettings(db, sm, func(context.Context, string) (bool, error) { return true, nil }))
		_, _ = c.Reconcile(ctx)
		rec, err := db.GetReleasedRecord(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		if rec != nil {
			if rec.Port != 8080 {
				t.Errorf("released port = %d, want the port the container was created with", rec.Port)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no copy after the app went live")
		}
		time.Sleep(requeueDelay)
	}
	if err := db.SaveDesiredService(ctx, func() store.DesiredService { d := *desired; d.Port = 9090; return d }()); err != nil {
		t.Fatal(err)
	}
	if ports, err := db.ReleasedPorts(ctx); err != nil || len(ports) != 1 || ports[0].Port != 8080 {
		t.Errorf("released ports = %v, %v, want 8080 while the change waits", ports, err)
	}
}

func TestUnprotectedRecreateRetiresOldPort(t *testing.T) {
	r := newReleasedRig(t, false, true)
	ctx := context.Background()
	svc, err := r.db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Port = 9090
	if err := r.db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	r.loseContainer()
	r.reconcile(t)
	if ports, err := r.db.ReleasedPorts(ctx); err != nil || len(ports) != 0 {
		t.Errorf("released ports = %v, %v, want none once the container has the new one", ports, err)
	}
}

func TestUnreadableReleasedSettingsRestartExistingContainer(t *testing.T) {
	for _, strategy := range []string{strategyBlueGreen, strategyRecreate, strategyRolling} {
		t.Run(strategy, func(t *testing.T) {
			r := newReleasedRig(t, true, true)
			ctx := context.Background()
			svc, err := r.db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			// Saved port settings the container was not created with must not get it replaced.
			hostPort := 8099
			svc.Strategy, svc.Port, svc.HostPort = strategy, 9090, &hostPort
			if err := r.db.SaveDesiredService(ctx, *svc); err != nil {
				t.Fatal(err)
			}
			r.breakCopy(t)
			name, creates := r.rt.names()[0], r.rt.createCalls
			r.stopContainer(name)
			for range 2 {
				r.reconcile(t)
				if !running(r.rt, name) || r.rt.count() != 1 || r.rt.createCalls != creates {
					t.Fatalf("running = %v, containers = %v, %d new creates, want the old one started", running(r.rt, name), r.rt.names(), r.rt.createCalls-creates)
				}
			}

			r.stopContainer(name)
			r.rt.startErr = errors.New("no such network")
			if _, err := r.c.Reconcile(ctx); err == nil {
				t.Error("a failed start was reported as fine")
			}
			if r.rt.count() != 1 || r.rt.createCalls != creates {
				t.Errorf("containers = %v, want the one that failed to start kept", r.rt.names())
			}
		})
	}
}

func TestUnreadableCopyAfterRotationIsNoWaitingChange(t *testing.T) {
	r := newReleasedRig(t, true, true)
	ctx := context.Background()
	r.save(t, "rotated", map[string]string{"A": "1"})
	svc, err := r.db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	// What a restart after a rotation records; the hash next to the copy stays that of the release.
	snap := r.c.appliedSnapshot(ctx, r.rt.names()[0], svc)
	snap.AppliedAt = time.Now()
	if err := r.db.SaveAppliedConfig(ctx, *snap); err != nil {
		t.Fatal(err)
	}
	r.breakCopy(t)
	r.loseContainer()
	r.reconcile(t)
	if got := r.rt.lastCreateEnv["TOKEN"]; got != "rotated" {
		t.Errorf("recreated with TOKEN=%q, want the rotated value since nothing waits", got)
	}
}

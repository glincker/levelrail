package database

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// failingRuntime refuses to start any container built from badImage.
type failingRuntime struct {
	*fakeRuntime
	badImage string
	started  map[string]bool
	policies map[string]string
	onStop   func()
}

func (r *failingRuntime) Stop(ctx context.Context, id string, grace time.Duration) error {
	if r.onStop != nil {
		r.onStop()
	}
	return r.fakeRuntime.Stop(ctx, id, grace)
}

func (r *failingRuntime) InspectExitState(ctx context.Context, name string) (*docker.ExitState, error) {
	cs, err := r.InspectByName(ctx, name)
	if cs == nil || err != nil {
		return nil, err
	}
	es := &docker.ExitState{Running: cs.Running}
	if cs.Running || r.started[cs.ID] {
		es.StartedAt = time.Unix(1, 0)
	}
	return es, nil
}

func (r *failingRuntime) Start(ctx context.Context, id string) error {
	r.mu.Lock()
	bad := false
	for _, cs := range r.containers {
		bad = bad || (cs.ID == id && cs.Image == r.badImage)
	}
	r.mu.Unlock()
	if bad {
		return errors.New("exec format error")
	}
	return r.fakeRuntime.Start(ctx, id)
}

type renamingRuntime struct{ *failingRuntime }

func (r renamingRuntime) SyncRestartPolicy(_ context.Context, id, want string) (bool, error) {
	r.policies[id] = want
	return true, nil
}

func (r renamingRuntime) RenameContainer(_ context.Context, id, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for old, cs := range r.containers {
		if cs.ID == id {
			delete(r.containers, old)
			cs.Name = name
			r.containers[name] = cs
			return nil
		}
	}
	return errors.New("no such container")
}

func TestController_Reconcile_FailedReplaceKeepsDatabaseUp(t *testing.T) {
	for _, canRename := range []bool{true, false} {
		base := &failingRuntime{fakeRuntime: newFakeRuntime(), badImage: "redis:7", policies: map[string]string{}}
		base.seed(containerName("main"), "redis:6", true)
		var rt docker.Runtime = base
		if canRename {
			rt = renamingRuntime{base}
		}
		before, _ := base.InspectByName(context.Background(), containerName("main"))
		oldID := before.ID
		c := New("main", &fakeStore{db: &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}}, rt)

		if _, err := c.Reconcile(context.Background()); err == nil {
			t.Fatalf("rename=%v: Reconcile() error = nil, want the failed replace", canRename)
		}
		st, _ := base.InspectByName(context.Background(), containerName("main"))
		if st == nil || st.Image != "redis:6" || !st.Running {
			t.Fatalf("rename=%v: database container = %+v, want redis:6 running", canRename, st)
		}
		if canRename && st.ID != oldID {
			t.Fatalf("container id = %s, want the original %s", st.ID, oldID)
		}
		if parked, _ := base.InspectByName(context.Background(), containerName("main")+parkedSuffix); parked != nil {
			t.Fatalf("rename=%v: parked container left behind: %+v", canRename, parked)
		}
	}
}

const redisOld, redisNew = "redis:6", "redis:7"

// newReplaceRuntime holds a running redis:6 and cannot start redis:7.
func newReplaceRuntime() renamingRuntime {
	rt := renamingRuntime{&failingRuntime{fakeRuntime: newFakeRuntime(), badImage: redisNew, started: map[string]bool{}, policies: map[string]string{}}}
	rt.seed(containerName("main"), redisOld, true)
	return rt
}

func redisRow(version string) *store.DesiredDatabase {
	return &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: version}
}

func (r *failingRuntime) at(t *testing.T, name string) *docker.ContainerState {
	t.Helper()
	cs, err := r.InspectByName(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func TestReplaceNeverRestoresADatabaseThatIsNoLongerOurs(t *testing.T) {
	target := containerName("main")
	for name, change := range map[string]func(*fakeStore){
		"suspended": func(s *fakeStore) { row := *s.db; row.Suspended = true; s.db = &row },
		"moved":     func(s *fakeStore) { row := *s.db; row.NodeID = "node-b"; s.db = &row },
		"deleted":   func(s *fakeStore) { s.db, s.err = nil, store.ErrDatabaseNotFound },
	} {
		for _, canRename := range []bool{true, false} {
			rt := newReplaceRuntime()
			db := &fakeStore{db: redisRow("7")}
			rt.onStop = func() { change(db) }
			var used docker.Runtime = rt
			if !canRename {
				used = rt.failingRuntime
			}
			if _, err := New("main", db, used, WithHomeNode("")).Reconcile(context.Background()); err != nil {
				t.Errorf("%s rename=%v: Reconcile() error = %v, want a quiet stop", name, canRename, err)
			}
			if a, b := rt.at(t, target), rt.at(t, ParkedContainerName(target)); a != nil || b != nil {
				t.Errorf("%s rename=%v: containers left = %+v and %+v, want none", name, canRename, a, b)
			}
		}
	}
}

func TestReplaceKeepsTheOldContainerStoppedWhenTheRowIsUnreadable(t *testing.T) {
	rt := newReplaceRuntime()
	db := &fakeStore{db: redisRow("7")}
	rt.onStop = func() { db.err = errors.New("database is locked") }
	if _, err := New("main", db, rt).Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the failed replace")
	}
	parked := rt.at(t, ParkedContainerName(containerName("main")))
	if parked == nil || parked.Running || parked.Image != redisOld {
		t.Fatalf("parked container = %+v, want redis:6 kept and stopped", parked)
	}
}

func TestReplaceStopsAContainerThatWasReadAsStopped(t *testing.T) {
	rt := newReplaceRuntime()
	old := *rt.at(t, containerName("main"))
	old.Running = false // started again after this read
	c := New("main", &fakeStore{db: redisRow("8")}, rt)
	if err := c.replaceContainer(context.Background(), &old, docker.ContainerSpec{Name: old.Name, Image: "redis:8"}, certSwap{}); err != nil {
		t.Fatal(err)
	}
	if rt.stopCalls != 1 {
		t.Fatalf("stop calls = %d, want 1", rt.stopCalls)
	}
}

func TestReconcileRecoversAfterACrashedReplace(t *testing.T) {
	target := containerName("main")
	for name, tc := range map[string]struct {
		image        string // what the crashed pass left at the target name
		running, ran bool
		wantOld      bool
		wantParked   bool
	}{
		"target missing":       {wantOld: true},
		"target never started": {image: redisNew, wantOld: true},
		"target ran":           {image: redisNew, ran: true, wantParked: true},
		"target running":       {image: redisOld, running: true},
	} {
		rt := newReplaceRuntime()
		oldID := rt.at(t, target).ID
		if err := rt.Stop(context.Background(), oldID, 0); err != nil {
			t.Fatal(err)
		}
		if err := rt.RenameContainer(context.Background(), oldID, ParkedContainerName(target)); err != nil {
			t.Fatal(err)
		}
		if tc.image != "" {
			rt.seed(target, tc.image, tc.running)
			rt.started[rt.at(t, target).ID] = tc.ran
		}
		// The change was reverted, so a restored container just starts.
		version := "6"
		if tc.ran {
			version = "7"
		}
		_, _ = New("main", &fakeStore{db: redisRow(version)}, rt).Reconcile(context.Background())

		got := rt.at(t, target)
		if tc.wantOld && (got == nil || got.ID != oldID || !got.Running) {
			t.Errorf("%s: target = %+v, want the old container %s running", name, got, oldID)
		}
		if !tc.wantOld && (got == nil || got.ID == oldID) {
			t.Errorf("%s: target = %+v, want the new container", name, got)
		}
		parked := rt.at(t, ParkedContainerName(target))
		if (parked != nil) != tc.wantParked || (parked != nil && parked.Running) {
			t.Errorf("%s: parked = %+v, want kept=%v and stopped", name, parked, tc.wantParked)
		}
	}
}

func TestRecoveryLeavesAParkedContainerOfAnOlderFence(t *testing.T) {
	rt := newReplaceRuntime()
	target := containerName("main")
	parkedName := ParkedContainerName(target)
	if err := rt.RenameContainer(context.Background(), rt.at(t, target).ID, parkedName); err != nil {
		t.Fatal(err)
	}
	c := New("main", &fakeStore{db: redisRow("6")}, rt)
	c.fence = &store.DatabaseFence{Epoch: 3}
	if _, err := c.recoverParked(context.Background(), nil, store.EngineRedis, nil); err != nil {
		t.Fatal(err)
	}
	if parked := rt.at(t, parkedName); rt.at(t, target) != nil || parked == nil || parked.Running {
		t.Fatalf("parked = %+v, want it left in place and stopped", parked)
	}
}

func TestParkedContainerCannotRestartOnItsOwn(t *testing.T) {
	rt := newReplaceRuntime()
	oldID := rt.at(t, containerName("main")).ID
	whileParked := ""
	starts := startHook{rt, func() {
		if whileParked == "" {
			whileParked = rt.policies[oldID]
		}
	}}
	c := New("main", &fakeStore{db: redisRow("7")}, starts, WithRestartPolicy(policyOf("unless-stopped")))
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the failed replace")
	}
	if whileParked != "no" || rt.policies[oldID] != "unless-stopped" {
		t.Fatalf("policy while parked = %q, after restore = %q, want no and unless-stopped", whileParked, rt.policies[oldID])
	}
}

type startHook struct {
	renamingRuntime
	before func()
}

func (r startHook) Start(ctx context.Context, id string) error {
	r.before()
	return r.renamingRuntime.Start(ctx, id)
}

func TestFailedReplaceIsNotRetriedUntilTheSpecChanges(t *testing.T) {
	rt := newReplaceRuntime()
	db := &fakeStore{db: redisRow("7")}
	shared := NewSharedState()
	now := time.Unix(1000, 0)
	pass := func() error {
		now = now.Add(24 * time.Hour) // past any recreate backoff
		c := New("main", db, rt, WithSharedState(shared))
		c.now = func() time.Time { return now }
		_, err := c.Reconcile(context.Background())
		return err
	}
	if err := pass(); err == nil {
		t.Fatal("first pass: error = nil, want the failed replace")
	}
	stops := rt.stopCalls
	if err := pass(); err != nil {
		t.Fatalf("held pass: error = %v, want none", err)
	}
	if cs := rt.at(t, containerName("main")); rt.stopCalls != stops || cs == nil || !cs.Running {
		t.Fatalf("held pass stopped the healthy database: stops %d, want %d, container %+v", rt.stopCalls, stops, cs)
	}
	db.db = redisRow("8")
	if err := pass(); err != nil {
		t.Fatal(err)
	}
	if cs := rt.at(t, containerName("main")); cs == nil || cs.Image != "redis:8" || !cs.Running {
		t.Fatalf("container = %+v, want redis:8 running after the change", cs)
	}
}

func TestReplaceNeverRestoresOverAContainerThatRan(t *testing.T) {
	rt := newReplaceRuntime()
	target := containerName("main")
	ran := startHook{rt, func() {
		if cs := rt.containers[target]; cs != nil {
			rt.started[cs.ID] = true // ran, then died
		}
	}}
	if _, err := New("main", &fakeStore{db: redisRow("7")}, ran).Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the failed replace")
	}
	if cs := rt.at(t, target); cs == nil || cs.Image != redisNew {
		t.Fatalf("target = %+v, want the new container left", cs)
	}
	if parked := rt.at(t, ParkedContainerName(target)); parked == nil || parked.Running {
		t.Fatalf("parked = %+v, want it kept and stopped", parked)
	}
}

func TestRestoredContainerGetsAKeyItCanRead(t *testing.T) {
	rt := newReplaceRuntime()
	target := containerName("main")
	rt.badImage = ImageRef(store.EnginePostgres, "16")
	rt.seed(target, ImageRef(store.EnginePostgres, "16-alpine"), true)
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-main")
	if err != nil {
		t.Fatal(err)
	}
	c := New("main", &fakeStore{db: &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}}, rt,
		WithPostgresCredentials(&PostgresCredentials{Username: "main", Password: "s3cret"}),
		WithTLS(&TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}))
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the failed replace")
	}
	if cs := rt.at(t, target); cs == nil || !cs.Running || cs.Image != ImageRef(store.EnginePostgres, "16-alpine") {
		t.Fatalf("container = %+v, want the alpine one running", cs)
	}
	head, err := tar.NewReader(bytes.NewReader(rt.lastExecInput)).Next()
	if err != nil {
		t.Fatal(err)
	}
	if head.Uid != postgresAlpineUID {
		t.Fatalf("key owner = %d, want %d", head.Uid, postgresAlpineUID)
	}
}

func TestRemoveContainerAlsoRemovesTheParkedOne(t *testing.T) {
	rt := newReplaceRuntime()
	rt.seed(ParkedContainerName(containerName("main")), redisOld, true)
	if err := New("main", &fakeStore{db: redisRow("6")}, rt).RemoveContainer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := rt.count(); n != 0 {
		t.Fatalf("containers left = %d, want 0", n)
	}
}

// lateRuntime runs a hook around the steps of a restore.
type lateRuntime struct {
	renamingRuntime
	onRemove, onRestoreName func()
	startedIDs              []string
}

func (r *lateRuntime) Remove(ctx context.Context, id string, force bool) error {
	r.onRemove()
	return r.renamingRuntime.Remove(ctx, id, force)
}

func (r *lateRuntime) RenameContainer(ctx context.Context, id, name string) error {
	if name == containerName("main") {
		r.onRestoreName()
	}
	return r.renamingRuntime.RenameContainer(ctx, id, name)
}

func (r *lateRuntime) Start(ctx context.Context, id string) error {
	r.startedIDs = append(r.startedIDs, id)
	return r.renamingRuntime.Start(ctx, id)
}

func TestRestoreStopsWhenTheDatabaseIsSuspendedHalfway(t *testing.T) {
	for _, step := range []string{"before the rename", "before the start"} {
		db := &fakeStore{db: redisRow("7")}
		suspend := func() { row := *db.db; row.Suspended = true; db.db = &row }
		renamed := false
		rt := &lateRuntime{renamingRuntime: newReplaceRuntime(), onRemove: func() {}, onRestoreName: func() { renamed = true }}
		if step == "before the rename" {
			rt.onRemove = suspend
		} else {
			rt.onRestoreName = suspend
		}
		oldID := rt.at(t, containerName("main")).ID
		if _, err := New("main", db, rt).Reconcile(context.Background()); err != nil {
			t.Errorf("%s: Reconcile() error = %v, want a quiet stop", step, err)
		}
		if renamed || slices.Contains(rt.startedIDs, oldID) {
			t.Errorf("%s: the old container was brought back (renamed=%v, started=%v)", step, renamed, rt.startedIDs)
		}
		if n := rt.count(); n != 0 {
			t.Errorf("%s: containers left = %d, want 0", step, n)
		}
	}
}

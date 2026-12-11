package backup

import (
	"bytes"
	"context"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

type pitrBucket struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func (m *pitrBucket) Upload(_ context.Context, _ Destination, key string, r io.Reader, _ int64) error {
	body, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = body
	return nil
}

func (m *pitrBucket) Download(_ context.Context, _ Destination, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return io.NopCloser(bytes.NewReader(m.objects[key])), nil
}

func (m *pitrBucket) Delete(_ context.Context, _ Destination, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

func (m *pitrBucket) List(_ context.Context, _ Destination, prefix string) ([]RemoteObject, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []RemoteObject
	for k, v := range m.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, RemoteObject{Key: k, Size: int64(len(v))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

type mongoLiveStore struct {
	t             *testing.T
	rt            *docker.Client
	backup        store.BackupHistory
	container     string
	volume        string
	history       store.PITRRestoreHistory
	status, error string
}

func (s *mongoLiveStore) GetBackupHistory(context.Context, string) (store.BackupHistory, error) {
	return s.backup, nil
}

func (s *mongoLiveStore) GetBackupTarget(context.Context, string) (store.BackupTarget, error) {
	return store.BackupTarget{ID: "t1", Endpoint: LocalEndpointScheme + "unused"}, nil
}

func (s *mongoLiveStore) StartPITRRestoreHistory(_ context.Context, h store.PITRRestoreHistory) error {
	s.history = h
	return nil
}

func (s *mongoLiveStore) NotePITRRestoreHistory(context.Context, string, string) error { return nil }

func (s *mongoLiveStore) FinishPITRRestoreHistory(_ context.Context, _, status, errMsg, _ string) error {
	s.status, s.error = status, errMsg
	return nil
}

func (s *mongoLiveStore) GetConditions(context.Context, string) ([]reconcile.Condition, error) {
	return []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue}}, nil
}

func (s *mongoLiveStore) UpdateDatabaseSuspended(ctx context.Context, _ string, suspended bool) error {
	if suspended {
		removeContainerIfExists(ctx, s.t, s.rt, s.container)
		return nil
	}
	startLiveMongo(ctx, s.t, s.rt, s.container, s.volume, nil)
	return nil
}

func startLiveMongo(ctx context.Context, t *testing.T, rt *docker.Client, name, volume string, command []string) {
	t.Helper()
	id, err := rt.Create(ctx, docker.ContainerSpec{
		Name: name, Image: "mongo:7", Command: command,
		Env: map[string]string{"MONGO_INITDB_ROOT_USERNAME": "root", "MONGO_INITDB_ROOT_PASSWORD": "live-test-only"},
		Volumes: []docker.VolumeMount{
			{Name: volume, ContainerPath: "/data/db"},
			{Name: volume + "-config", ContainerPath: "/data/configdb"},
		},
	})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	if err := rt.Start(ctx, id); err != nil {
		t.Fatalf("start %s: %v", name, err)
	}
}

func mongoLiveEval(ctx context.Context, t *testing.T, rt *docker.Client, container, js string) string {
	t.Helper()
	out, err := execCapture(ctx, rt, container, []string{"sh", "-c", `mongosh --quiet "mongodb://127.0.0.1:27017/?directConnection=true" -u "$MONGO_INITDB_ROOT_USERNAME" -p "$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin --eval "$1"`, "sh", js})
	if err != nil {
		t.Fatalf("mongosh %q in %s: %v %s", js, container, err, out)
	}
	return strings.TrimSpace(out)
}

func TestMongoPITRRestoreLive(t *testing.T) {
	rt := liveRuntime(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	suffix, err := randomHelperSuffix()
	if err != nil {
		t.Fatal(err)
	}
	srcName, newName := "lr-mongopitr-src-"+suffix, "lr-mongopitr-new-"+suffix
	srcVol, newVol := srcName+"-data", newName+"-data"
	removeVolumeAfterTest(t, rt, srcVol, srcVol+"-config", newVol, newVol+"-config")
	t.Cleanup(func() {
		cctx, ccancel := context.WithTimeout(context.Background(), time.Minute)
		defer ccancel()
		removeContainerIfExists(cctx, t, rt, srcName)
		removeContainerIfExists(cctx, t, rt, newName)
	})

	startLiveMongo(ctx, t, rt, srcName, srcVol, []string{"bash", "-c", `head -c 756 /dev/urandom | base64 | tr -d '\n' > /tmp/k; chmod 400 /tmp/k; chown mongodb:mongodb /tmp/k; exec docker-entrypoint.sh mongod --replSet rs0 --keyFile /tmp/k --bind_ip_all`})
	waitReady(ctx, t, rt, srcName, []string{"sh", "-c", mongoListeningScript}, 3*time.Minute)
	enabledAt := time.Now().UTC().Truncate(time.Second)
	mongoLiveEval(ctx, t, rt, srcName, `rs.initiate({_id: "rs0", members: [{_id: 0, host: "localhost:27017"}]}); while (!db.hello().isWritablePrimary) { sleep(200) }`)
	pause := func() { time.Sleep(2100 * time.Millisecond) }
	mongoLiveEval(ctx, t, rt, srcName, `db.getSiblingDB("shop").items.insertMany([{_id: "base"}, {_id: "gone"}])`)
	pause()

	started := time.Now().UTC()
	objects := &pitrBucket{objects: map[string][]byte{}}
	dump, err := (&ContainerDumper{Runtime: rt}).Dump(ctx, store.EngineMongoDB, srcName)
	if err != nil {
		t.Fatalf("dump: %v", err)
	}
	if err := objects.Upload(ctx, Destination{}, "base", dump, 0); err != nil {
		t.Fatalf("dump: %v", err)
	}
	_ = dump.Close()
	finished := time.Now().UTC()
	pause()

	mongoLiveEval(ctx, t, rt, srcName, `const d = db.getSiblingDB("shop"); d.items.insertOne({_id: "before"}); d.items.deleteOne({_id: "gone"}); d.items.updateOne({_id: "base"}, {$set: {v: 2}}); db.getSiblingDB("fresh").made.insertOne({_id: "new-db"}); const s = db.getMongo().startSession(); s.withTransaction(() => { s.getDatabase("shop").items.insertOne({_id: "txn"}) })`)
	pause()
	target := time.Now().UTC().Truncate(time.Second)
	pause()
	mongoLiveEval(ctx, t, rt, srcName, `const d = db.getSiblingDB("shop"); d.items.insertOne({_id: "after"}); d.items.deleteOne({_id: "base"})`)
	pause()

	src := store.DesiredDatabase{
		Name: srcName, Engine: store.EngineMongoDB, CreatedAt: enabledAt.Add(-time.Minute).Format(time.RFC3339),
		OplogTargetID: "t1", OplogEnabledAt: enabledAt.Format(time.RFC3339),
	}
	shipper := &OplogShipper{Runtime: rt, Uploader: objects, Lister: objects, Deleter: objects}
	prefix := OplogPrefix(src.WALKeyRoot(), enabledAt)
	for range 10 {
		n, err := shipper.Ship(ctx, Destination{}, prefix, srcName)
		if err != nil {
			t.Fatalf("ship: %v", err)
		}
		if n == 0 {
			break
		}
	}

	st := &mongoLiveStore{t: t, rt: rt, container: newName, volume: newVol, backup: store.BackupHistory{
		ID: "b1", DatabaseName: srcName, Status: store.BackupStatusSucceeded, TargetID: "t1", ObjectKey: "base",
		StartedAt: started.Format(time.RFC3339), FinishedAt: finished.Format(time.RFC3339),
	}}
	runner := &MongoPITRRunner{
		Store: st, Downloader: objects, Lister: objects, Restorer: &ContainerRestorer{Runtime: rt},
		Runtime: rt, ReadyTimeout: 3 * time.Minute, PollInterval: time.Second,
	}
	req := MongoPITRRestore{
		HistoryID: "h1", Source: src, NewName: newName, BackupID: "b1", Target: target,
		NewContainer: newName, NewDataVolume: newVol, NewController: "database/" + newName,
	}
	for _, bad := range []time.Time{finished.Add(-time.Second), time.Now().Add(time.Hour)} {
		outside := req
		outside.Target = bad
		if err := runner.Validate(ctx, outside); err == nil {
			t.Errorf("Validate(%s) accepted a time outside the window", bad)
		}
	}
	over := req
	over.NewDataVolume = srcVol
	if err := runner.Validate(ctx, over); err == nil {
		t.Error("Validate accepted an existing volume")
	}
	if err := runner.Validate(ctx, req); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if err := runner.Run(ctx, req); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if st.status != store.BackupStatusSucceeded {
		t.Fatalf("status = %q %q", st.status, st.error)
	}
	got := mongoLiveEval(ctx, t, rt, newName, `print(JSON.stringify([db.getSiblingDB("shop").items.find().sort({_id: 1}).toArray(), db.getSiblingDB("fresh").made.find().toArray()]))`)
	if want := `[[{"_id":"base","v":2},{"_id":"before"},{"_id":"txn"}],[{"_id":"new-db"}]]`; got != want {
		t.Fatalf("restored docs = %s, want %s", got, want)
	}
	// A restore that fails after the database started must leave nothing usable.
	for k := range objects.objects {
		if strings.HasPrefix(k, prefix) {
			objects.objects[k] = []byte("not bson")
		}
	}
	bad := req
	bad.NewName, bad.NewContainer, bad.NewDataVolume = newName+"-bad", newName+"-bad", newName+"-bad-data"
	st.container, st.volume = bad.NewContainer, bad.NewDataVolume
	removeVolumeAfterTest(t, rt, bad.NewDataVolume, bad.NewDataVolume+"-config")
	t.Cleanup(func() { removeContainerIfExists(context.Background(), t, rt, bad.NewContainer) })
	if err := runner.Run(ctx, bad); err == nil || st.status != store.BackupStatusFailed {
		t.Fatalf("corrupt oplog: err = %v, status = %q", err, st.status)
	}
	if state, err := rt.InspectByName(ctx, bad.NewContainer); err != nil || state != nil {
		t.Errorf("failed restore left a container: %v %v", state, err)
	}
	if exists, err := rt.VolumeExists(ctx, bad.NewDataVolume); err != nil || exists {
		t.Errorf("failed restore left its volume: %v %v", exists, err)
	}
}

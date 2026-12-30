package cpbackup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/objectstore/objectstoretest"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type slotEnv struct {
	client *objectstore.Client
	opts   RestoreOptions
	now    time.Time
}

// newSlotEnv ships both standby slots, signed, one minute apart.
func newSlotEnv(t *testing.T) *slotEnv {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "levelrail.db")
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	srv := objectstoretest.New("bk")
	t.Cleanup(srv.Close)
	client, err := objectstore.New(objectstore.Config{Endpoint: srv.URL, Bucket: "bk", AccessKeyID: "k", SecretAccessKey: "s", PathStyle: true, HTTPClient: &http.Client{Timeout: 10 * time.Second}, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	gen, err := GenerateIdentity(false)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := age.ParseIdentities(strings.NewReader(gen.Secret))
	if err != nil {
		t.Fatal(err)
	}
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	e := &slotEnv{client: client, now: time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)}
	svc := NewService(db, db, fakeDest{buckets: map[string]Bucket{"t": client}}, t.TempDir(), "v-test", DefaultOptions(), nil)
	svc.Now = func() time.Time { return e.now }
	svc.ManifestSigner = func() (string, func([]byte) string) { return mk.Fingerprint(), mk.ManifestMAC }
	if err := svc.UpdateConfig(ctx, ConfigUpdate{Enabled: true, TargetID: "t", Recipients: []string{gen.Recipient}}); err != nil {
		t.Fatal(err)
	}
	rep := &Replicator{Svc: svc, DBPath: dbPath, Interval: time.Minute, TargetID: "t", Prefix: StandbyPrefix}
	for range 2 {
		e.now = e.now.Add(time.Minute)
		// A change in content, so both slots are written.
		if err := db.AckCPDREscrow(ctx, e.now); err != nil {
			t.Fatal(err)
		}
		rep.forceNext()
		if ok, err := rep.Tick(ctx); err != nil || !ok {
			t.Fatalf("ship: ok=%v err=%v", ok, err)
		}
	}
	e.opts = RestoreOptions{
		LivePath: filepath.Join(t.TempDir(), "levelrail.db"), Identities: ids, DryRun: true,
		MasterKey: &KeyCheck{Source: "test", Fingerprint: mk.Fingerprint(), Unwraps: mk.CountUnwrappable, MAC: mk.ManifestMAC},
		Now:       func() time.Time { return e.now },
	}
	return e
}

func (e *slotEnv) copies(t *testing.T) []SlotCopy {
	t.Helper()
	copies, _, err := ListSlots(context.Background(), e.client, StandbyPrefix+"/")
	if err != nil || len(copies) != 2 {
		t.Fatalf("copies = %v, %v", copies, err)
	}
	return copies
}

func (e *slotEnv) edit(t *testing.T, key string, change func(*Manifest)) {
	t.Helper()
	m, err := FetchManifest(context.Background(), e.client, key)
	if err != nil {
		t.Fatal(err)
	}
	change(&m)
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	e.put(t, ManifestKey(key), string(raw))
}

func (e *slotEnv) put(t *testing.T, key, body string) {
	t.Helper()
	if err := e.client.Put(context.Background(), key, strings.NewReader(body), "application/octet-stream", ""); err != nil {
		t.Fatal(err)
	}
}

func (e *slotEnv) latest(t *testing.T) (SlotCopy, error) {
	t.Helper()
	got, err := LatestSlot(context.Background(), e.client, StandbyPrefix+"/", e.opts)
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(e.opts.LivePath), ".restore-*")); len(left) != 0 {
		t.Fatalf("work files left: %v", left)
	}
	return got, err
}

func TestLatestSlot(t *testing.T) {
	e := newSlotEnv(t)
	c := e.copies(t)
	got, err := e.latest(t)
	if err != nil || got.Key != c[0].Key || !got.CreatedAt.Equal(e.now) || len(got.Skipped) != 0 {
		t.Fatalf("newest = %+v, %v", got, err)
	}
	e.put(t, c[0].Key, "corrupt")
	got, err = e.latest(t)
	if err != nil || got.Key != c[1].Key || len(got.Skipped) != 1 {
		t.Fatalf("fallback = %+v, %v", got, err)
	}
	e.put(t, StandbyPrefix+"/inst-other/slot-a"+dataSuffix, "x")
	_, err = e.latest(t)
	if !errors.Is(err, ErrManyInstalls) || !strings.Contains(err.Error(), "inst-other") || !strings.Contains(err.Error(), got.InstallID) {
		t.Fatalf("two installs: %v", err)
	}
}

func TestLatestSlot_TamperedManifest(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Manifest)
		want   string
	}{
		"re-dated with the signature kept": {func(m *Manifest) { m.CreatedAt = m.CreatedAt.Add(time.Minute) }, "signature does not match"},
		"re-dated and unsigned":            {func(m *Manifest) { m.CreatedAt, m.MAC = m.CreatedAt.Add(time.Minute), "" }, "differs from the encrypted payload"},
		"future time":                      {func(m *Manifest) { m.CreatedAt = m.CreatedAt.Add(time.Hour) }, "in the future"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSlotEnv(t)
			copies := e.copies(t)
			e.edit(t, copies[0].Key, c.change)
			got, err := e.latest(t)
			if err != nil || got.Key != copies[1].Key || len(got.Skipped) != 1 || !strings.Contains(got.Skipped[0], c.want) {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestLatestSlot_SignedWinsOverUnsigned(t *testing.T) {
	e := newSlotEnv(t)
	c := e.copies(t)
	e.edit(t, c[0].Key, func(m *Manifest) { m.MAC = "" })
	got, err := e.latest(t)
	if err != nil || got.Key != c[1].Key || len(got.Skipped) != 1 || !got.Authenticated {
		t.Fatalf("with the key: %+v, %v", got, err)
	}
	e.opts.MasterKey = nil
	got, err = e.latest(t)
	if err != nil || got.Key != c[0].Key || got.Authenticated {
		t.Fatalf("without the key: %+v, %v", got, err)
	}
	rep, err := Restore(context.Background(), NewBucketSource(e.client, got.Key), e.opts)
	if err != nil || rep.Authenticated || !strings.Contains(rep.Checks[1].Detail, "unverified") {
		t.Fatalf("unverified report: %+v, %v", rep, err)
	}
}

type brokenManifests struct{ Bucket }

func (b brokenManifests) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	if strings.HasSuffix(key, manifestSuffix) {
		return nil, 0, errors.New("access denied")
	}
	return b.Bucket.Get(ctx, key)
}

func TestListSlots_ManifestErrors(t *testing.T) {
	e := newSlotEnv(t)
	c := e.copies(t)
	if _, _, err := ListSlots(context.Background(), brokenManifests{e.client}, StandbyPrefix+"/"); err == nil || !strings.Contains(err.Error(), "access denied") {
		t.Fatalf("read error swallowed: %v", err)
	}
	if err := e.client.Delete(context.Background(), ManifestKey(c[0].Key)); err != nil {
		t.Fatal(err)
	}
	copies, skipped, err := ListSlots(context.Background(), e.client, StandbyPrefix+"/")
	if err != nil || len(copies) != 1 || len(skipped) != 1 || !strings.Contains(skipped[0], "no manifest") {
		t.Fatalf("missing manifest: %v %v %v", copies, skipped, err)
	}
}

func TestRestore_PinnedManifest(t *testing.T) {
	e := newSlotEnv(t)
	got, err := e.latest(t)
	if err != nil {
		t.Fatal(err)
	}
	e.edit(t, got.Key, func(m *Manifest) { m.MAC = "" })
	opts := e.opts
	opts.Pin = got.Pin
	if _, err := Restore(context.Background(), NewBucketSource(e.client, got.Key), opts); !errors.Is(err, ErrBackupChanged) {
		t.Fatalf("changed manifest: %v", err)
	}
}

func TestSwapCommit_KeepsWALWhenRenameFails(t *testing.T) {
	live := filepath.Join(t.TempDir(), "levelrail.db")
	for _, p := range []string{live, live + "-wal"} {
		if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := swapPlan{live: live, staged: live + ".missing"}
	if err := p.commit(); err == nil {
		t.Fatal("commit of a missing file succeeded")
	}
	if raw, err := os.ReadFile(filepath.Clean(live + "-wal")); err != nil || string(raw) != "old" {
		t.Fatalf("WAL lost: %q %v", raw, err)
	}
}

func TestSweepRestoreWork(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{restoreWorkPrefix + "1", restoreStagePrefix + "2.tmp", "keep"} {
		if err := os.Mkdir(filepath.Join(dir, n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	unlock, err := LockRestore(dir)
	if err != nil {
		t.Fatal(err)
	}
	SweepRestoreWork(dir)
	if left, err := filepath.Glob(filepath.Join(dir, ".restore-*")); err != nil || len(left) != 2 {
		t.Fatalf("swept under a running restore: %v %v", left, err)
	}
	unlock()
	SweepRestoreWork(dir)
	left, err := os.ReadDir(dir)
	if err != nil || len(left) != 2 || left[0].Name() != "keep" || left[1].Name() != restoreLockName {
		t.Fatalf("left = %v, %v", left, err)
	}
}

package objectstorage

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

type memSecrets map[string]string

func (m memSecrets) Exists(_ context.Context, s, k string) (bool, error) {
	_, ok := m[s+"|"+k]
	return ok, nil
}

func (m memSecrets) Resolve(_ context.Context, s, k string) (string, error) { return m[s+"|"+k], nil }

func (m memSecrets) SetValue(_ context.Context, s, k, v string) error {
	m[s+"|"+k] = v
	return nil
}

type fakeRuntime struct {
	docker.Runtime
	state *docker.ContainerState
	spec  docker.ContainerSpec
}

func (f *fakeRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return f.state, nil
}
func (f *fakeRuntime) EnsureVolume(context.Context, string) error { return nil }
func (f *fakeRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.spec = spec
	f.state = &docker.ContainerState{ID: "c1", Name: spec.Name, Image: spec.Image, Labels: spec.Labels}
	return "c1", nil
}
func (f *fakeRuntime) Start(context.Context, string) error { f.state.Running = true; return nil }
func (f *fakeRuntime) Stop(context.Context, string, time.Duration) error {
	return nil
}
func (f *fakeRuntime) Remove(context.Context, string, bool) error { f.state = nil; return nil }

// fakeGateway holds accounts, bucket owners, and the policy and CORS of each bucket.
type fakeGateway struct {
	down      bool
	accounts  map[string]string
	owners    map[string]string
	policies  map[string]bool
	cors      map[string][]objectstore.CORSRule
	createErr error

	publicACL    map[string]bool
	holdsObjects bool
}

func newFakeGateway() *fakeGateway {
	return &fakeGateway{accounts: map[string]string{}, owners: map[string]string{}, policies: map[string]bool{}, cors: map[string][]objectstore.CORSRule{}, publicACL: map[string]bool{}}
}

func (g *fakeGateway) Healthy(context.Context) error {
	if g.down {
		return errors.New("connection refused")
	}
	return nil
}
func (g *fakeGateway) Admin(objectstore.Account) AdminAPI { return g }
func (g *fakeGateway) Bucket(_ objectstore.Account, name string) (BucketAPI, error) {
	return &fakeBucket{g, name}, nil
}
func (g *fakeGateway) ListAccounts(context.Context) ([]string, error) {
	var out []string
	for a := range g.accounts {
		out = append(out, a)
	}
	return out, nil
}
func (g *fakeGateway) CreateAccount(_ context.Context, a objectstore.Account) error {
	g.accounts[a.Access] = a.Secret
	return nil
}
func (g *fakeGateway) SetAccountSecret(_ context.Context, a objectstore.Account) error {
	g.accounts[a.Access] = a.Secret
	return nil
}
func (g *fakeGateway) DeleteAccount(_ context.Context, a string) error {
	delete(g.accounts, a)
	return nil
}
func (g *fakeGateway) ListBuckets(context.Context) ([]objectstore.BucketOwner, error) {
	var out []objectstore.BucketOwner
	for n, o := range g.owners {
		out = append(out, objectstore.BucketOwner{Name: n, Owner: o})
	}
	return out, nil
}
func (g *fakeGateway) CreateBucket(_ context.Context, name, owner string) error {
	if g.createErr != nil {
		return g.createErr
	}
	g.owners[name] = owner
	return nil
}
func (g *fakeGateway) SetBucketOwner(_ context.Context, name, owner string) error {
	g.owners[name] = owner
	return nil
}

type fakeBucket struct {
	g    *fakeGateway
	name string
}

func (b *fakeBucket) DeleteBucketPolicy(context.Context) error {
	delete(b.g.policies, b.name)
	return nil
}
func (b *fakeBucket) DeleteCORS(context.Context) error { delete(b.g.cors, b.name); return nil }
func (b *fakeBucket) PutCORS(_ context.Context, r []objectstore.CORSRule) error {
	b.g.cors[b.name] = r
	return nil
}
func (b *fakeBucket) DeletePrefix(context.Context, string) (objectstore.SweepResult, error) {
	return objectstore.SweepResult{}, nil
}
func (b *fakeBucket) ResetACL(context.Context) error { delete(b.g.publicACL, b.name); return nil }
func (b *fakeBucket) DeleteBucket(context.Context) error {
	if b.g.holdsObjects {
		return objectstore.ErrBucketNotEmpty
	}
	delete(b.g.owners, b.name)
	return nil
}

type fixture struct {
	db  *store.DB
	sec memSecrets
	gw  *fakeGateway
	rt  *fakeRuntime
	c   *Controller
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SaveObjectStorageSettings(ctx, store.ObjectStorageSettings{Enabled: true}); err != nil {
		t.Fatalf("SaveObjectStorageSettings() error = %v", err)
	}
	if _, err := db.CreateBuiltinBucket(ctx, store.StorageBucket{ID: "sb_1", Name: "media", BackendBucket: "lr-01"}); err != nil {
		t.Fatalf("CreateBuiltinBucket() error = %v", err)
	}
	f := &fixture{db: db, sec: memSecrets{}, gw: newFakeGateway(), rt: &fakeRuntime{}}
	f.c = New(db, f.sec, f.rt, WithContainerPrefix("acme"), WithGateway(f.gw))
	return f
}

func (f *fixture) pass(t *testing.T) reconcile.Result {
	t.Helper()
	res, err := f.c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	return res
}

func (f *fixture) bucket(t *testing.T) store.StorageBucket {
	t.Helper()
	b, err := f.db.GetStorageBucket(context.Background(), "sb_1")
	if err != nil {
		t.Fatalf("GetStorageBucket() error = %v", err)
	}
	return b
}

func TestReconcileProvisionsBucket(t *testing.T) {
	f := newFixture(t)
	f.pass(t)

	if got := f.rt.spec.Ports; len(got) != 1 || got[0].HostIP != "127.0.0.1" {
		t.Errorf("ports = %+v, want loopback only", got)
	}
	access := f.sec["backup-target/bt_obj_sb_1|access_key_id"]
	if access == "" || f.gw.owners["lr-01"] != access {
		t.Errorf("owner = %q, want the bucket's own account %q", f.gw.owners["lr-01"], access)
	}
	if b := f.bucket(t); b.State != store.BucketStateReady {
		t.Errorf("state = %q (%s), want ready", b.State, b.StateReason)
	}
	target, err := f.db.GetBackupTarget(context.Background(), "bt_obj_sb_1")
	if err != nil || target.Endpoint != "http://127.0.0.1:5560" {
		t.Errorf("target = %+v, %v", target, err)
	}
}

func TestReconcileUndoesPolicyAndCORSChanges(t *testing.T) {
	f := newFixture(t)
	if err := f.db.SetDashboardURL(context.Background(), "https://panel.example.com/x"); err != nil {
		t.Fatalf("SetDashboardURL() error = %v", err)
	}
	f.pass(t)

	// What the app key can do with the bucket it owns.
	f.gw.policies["lr-01"] = true
	f.gw.cors["lr-01"] = []objectstore.CORSRule{{AllowedOrigins: []string{"*"}, AllowedMethods: []string{"DELETE"}}}
	f.pass(t)

	if f.gw.policies["lr-01"] {
		t.Error("bucket policy survived a pass")
	}
	got := f.gw.cors["lr-01"]
	if len(got) != 1 || !slices.Equal(got[0].AllowedOrigins, []string{"https://panel.example.com"}) {
		t.Errorf("cors = %+v, want only the dashboard origin", got)
	}
}

func TestReconcileResumesHalfDoneBuckets(t *testing.T) {
	tests := []struct {
		name  string
		wreck func(f *fixture, access string)
	}{
		{"account missing", func(f *fixture, access string) { delete(f.gw.accounts, access) }},
		{"bucket missing", func(f *fixture, _ string) { delete(f.gw.owners, "lr-01") }},
		{"wrong owner", func(f *fixture, _ string) { f.gw.owners["lr-01"] = "someone" }},
		{"half a key pair", func(f *fixture, _ string) { delete(f.sec, "backup-target/bt_obj_sb_1|access_key_id") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.pass(t)
			tt.wreck(f, f.sec["backup-target/bt_obj_sb_1|access_key_id"])
			f.pass(t)
			access := f.sec["backup-target/bt_obj_sb_1|access_key_id"]
			if _, ok := f.gw.accounts[access]; !ok || f.gw.owners["lr-01"] != access {
				t.Errorf("account %q, owner %q after repair", access, f.gw.owners["lr-01"])
			}
		})
	}
}

func TestReconcileFailures(t *testing.T) {
	f := newFixture(t)
	f.gw.down = true
	res := f.pass(t)
	if res.Conditions[0].Reason != "GatewayUnavailable" || res.RequeueAfter == 0 {
		t.Errorf("result = %+v, want a retry", res)
	}
	if b := f.bucket(t); b.State != store.BucketStatePending {
		t.Errorf("state = %q, want pending", b.State)
	}

	f.gw.down, f.gw.createErr = false, errors.New("disk full")
	if _, err := f.c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the bucket failure")
	}
	if b := f.bucket(t); b.State != store.BucketStateFailed || !strings.Contains(b.StateReason, "disk full") {
		t.Errorf("bucket = %q %q, want failed with the reason", b.State, b.StateReason)
	}
}

func TestReconcileDeleteAndDisable(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.pass(t)
	if err := f.db.SaveObjectStorageSettings(ctx, store.ObjectStorageSettings{}); err != nil {
		t.Fatalf("SaveObjectStorageSettings() error = %v", err)
	}
	f.pass(t)
	if f.rt.state != nil || f.bucket(t).State != store.BucketStateFailed {
		t.Fatalf("disabled: container %v, bucket %q", f.rt.state, f.bucket(t).State)
	}
	if err := f.db.SaveObjectStorageSettings(ctx, store.ObjectStorageSettings{Enabled: true}); err != nil {
		t.Fatalf("SaveObjectStorageSettings() error = %v", err)
	}
	if err := f.db.MarkStorageBucketDeleting(ctx, "sb_1", false); err != nil {
		t.Fatalf("MarkStorageBucketDeleting() error = %v", err)
	}
	delete(f.gw.owners, "lr-01")
	f.pass(t)
	if _, err := f.db.GetStorageBucket(ctx, "sb_1"); !errors.Is(err, store.ErrStorageBucketNotFound) {
		t.Errorf("bucket still there: %v", err)
	}
	if len(f.gw.accounts) != 0 {
		t.Errorf("accounts left = %v", f.gw.accounts)
	}
}

func TestReconcileKeepsNonEmptyBucketAndPrivateACL(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.pass(t)
	f.gw.publicACL["lr-01"], f.gw.holdsObjects = true, true
	f.pass(t)
	if f.gw.publicACL["lr-01"] {
		t.Error("public ACL survived a pass")
	}
	if err := f.db.MarkStorageBucketDeleting(ctx, "sb_1", false); err != nil {
		t.Fatalf("MarkStorageBucketDeleting() error = %v", err)
	}
	f.pass(t)
	f.pass(t)
	if b := f.bucket(t); b.State != store.BucketStateReady || !strings.Contains(b.StateReason, "still has objects") {
		t.Errorf("bucket = %q %q, want ready with the reason", b.State, b.StateReason)
	}
}

package mcptools_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/mcptools"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tokenhash"
)

const undoDomain = "web.example.com"

// undoStack is the MCP tools wired to the real API router and store, so an
// undo is checked against stored state rather than a fake's replies.
type undoStack struct {
	db      *store.DB
	session *mcp.ClientSession
}

// undoResolver resolves every tag to one digest, so no test reaches a registry.
type undoResolver struct{ digest string }

func (r undoResolver) ResolveImage(_ context.Context, ref string, _ *docker.RegistryAuth, _ bool) (docker.ResolvedImage, error) {
	return docker.ResolvedImage{Ref: docker.PinImageRef(ref, r.digest), Digest: r.digest, Source: docker.ImageSourceRegistry}, nil
}

func newUndoStack(t *testing.T, resolver ...docker.ImageResolver) undoStack {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	const token = "undo-test-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "undo", Name: "undo", TokenHash: tokenhash.Sum(token), Abilities: []string{api.AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Port: 80, Domains: []string{undoDomain}}); err != nil {
		t.Fatal(err)
	}
	opts := []api.Option{api.WithLoadBalancers(db, nil, nil), api.WithStorage(api.StorageDeps{Buckets: db})}
	for _, r := range resolver {
		opts = append(opts, api.WithDeploySafety(db, r))
	}
	rt := api.NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), &brand.Brand{Name: "Test Platform", BinaryName: "testplatform"}, db, opts...)
	srv := httptest.NewServer(rt.Handler())
	t.Cleanup(srv.Close)

	server, _ := mcptools.NewServerWithOptions(apiclient.NewClient(srv.URL, token), mcptools.Options{Mode: mcptools.ModeFull, AllowWrite: true})
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "undo-test", Version: "0.0.0"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return undoStack{db: db, session: session}
}

// call runs one tool, failing on a tool error, and decodes into out when set.
func (s undoStack) call(t *testing.T, tool string, args map[string]any, out any) {
	t.Helper()
	res, err := s.session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if res.IsError {
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				t.Fatalf("%s: %s", tool, tc.Text)
			}
		}
		t.Fatalf("%s failed", tool)
	}
	if out == nil {
		return
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("%s: decode: %v", tool, err)
	}
}

func TestUndoUpdateScheduledTask(t *testing.T) {
	s := newUndoStack(t)
	var created apiclient.ScheduledTaskResource
	s.call(t, "add_scheduled_task", map[string]any{"name": "web", "command": []string{"true"}, "schedule": "0 3 * * *", "confirm": "web"}, &created)
	task := func() store.ScheduledTask {
		t.Helper()
		got, err := s.db.GetScheduledTask(context.Background(), created.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := task()

	s.call(t, "update_scheduled_task", map[string]any{"name": "web", "id": created.ID, "command": []string{"false"}, "schedule": "0 4 * * *", "enabled": false, "confirm": "web"}, nil)
	if got := task(); got.Enabled || got.Schedule != "0 4 * * *" {
		t.Fatalf("update not applied: %+v", got)
	}

	s.call(t, "update_scheduled_task", map[string]any{"name": "web", "id": created.ID, "command": before.Command, "schedule": before.Schedule, "enabled": before.Enabled, "confirm": "web"}, nil)
	got := task()
	if got.Enabled != before.Enabled || got.Schedule != before.Schedule || !reflect.DeepEqual(got.Command, before.Command) {
		t.Errorf("after undo = %+v, want %+v", got, before)
	}
}

func TestUndoDeleteDomainWellKnownFile(t *testing.T) {
	s := newUndoStack(t)
	content := "Contact: mailto:security@example.com\nExpires: " + time.Now().AddDate(0, 6, 0).UTC().Format(time.RFC3339) + "\n"
	args := map[string]any{"name": "web", "domain": undoDomain, "file": "security.txt"}
	set := map[string]any{"name": "web", "domain": undoDomain, "file": "security.txt", "content": content}
	stored := func() []string {
		t.Helper()
		files, err := s.db.ListWellKnownFiles(context.Background(), "web", undoDomain)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range files {
			out = append(out, f.Kind+"\n"+f.Content)
		}
		return out
	}
	s.call(t, "set_domain_wellknown_file", set, nil)
	before := stored()
	if len(before) != 1 {
		t.Fatalf("seed files = %q", before)
	}

	s.call(t, "delete_domain_wellknown_file", args, nil)
	if got := stored(); len(got) != 0 {
		t.Fatalf("delete left %q", got)
	}

	s.call(t, "set_domain_wellknown_file", set, nil)
	if got := stored(); !reflect.DeepEqual(got, before) {
		t.Errorf("after undo = %q, want %q", got, before)
	}
}

func TestUndoClearAppLoadBalancer(t *testing.T) {
	s := newUndoStack(t)
	stored := func() (string, bool) {
		t.Helper()
		cfg, ok, err := s.db.GetServiceLoadBalancer(context.Background(), "web")
		if err != nil {
			t.Fatal(err)
		}
		return cfg, ok
	}
	s.call(t, "set_app_load_balancer", map[string]any{"name": "web", "config": map[string]any{"algorithm": "least_conn", "drain_timeout": "10s"}}, nil)
	before, _ := stored()
	var read apiclient.LoadBalancerResource
	s.call(t, "get_app_load_balancer", map[string]any{"name": "web"}, &read)

	s.call(t, "clear_app_load_balancer", map[string]any{"name": "web"}, nil)
	if cfg, ok := stored(); ok {
		t.Fatalf("clear left %q", cfg)
	}

	s.call(t, "set_app_load_balancer", map[string]any{"name": "web", "config": read.Config}, nil)
	if got, ok := stored(); !ok || got != before {
		t.Errorf("after undo = %q, want %q", got, before)
	}
}

func TestUndoUnbindStorageBucket(t *testing.T) {
	s := newUndoStack(t)
	ctx := context.Background()
	if err := s.db.SaveBackupTarget(ctx, store.BackupTarget{ID: "tgt", Name: "tgt", Provider: "s3", Bucket: "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.CreateStorageBucket(ctx, store.StorageBucket{ID: "bkt", Name: "assets", TargetID: "tgt"}); err != nil {
		t.Fatal(err)
	}
	bind := map[string]any{"app": "web", "bucket_id": "bkt", "env_prefix": "MEDIA"}
	stored := func() []string {
		t.Helper()
		links, err := s.db.ListStorageBucketBindings(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, l := range links {
			out = append(out, l.Bucket.ID+" "+l.EnvPrefix)
		}
		return out
	}
	s.call(t, "bind_storage_bucket", bind, nil)
	before := stored()
	if len(before) != 1 {
		t.Fatalf("seed bindings = %q", before)
	}

	s.call(t, "unbind_storage_bucket", map[string]any{"app": "web", "bucket_id": "bkt"}, nil)
	if got := stored(); len(got) != 0 {
		t.Fatalf("unbind left %q", got)
	}

	s.call(t, "bind_storage_bucket", bind, nil)
	if got := stored(); !reflect.DeepEqual(got, before) {
		t.Errorf("after undo = %q, want %q", got, before)
	}
}

func TestUndoAbortCanary(t *testing.T) {
	s := newUndoStack(t)
	ctx := context.Background()
	start := map[string]any{"name": "web", "image": "nginx:2", "weight": 25}
	check := func() {
		t.Helper()
		rel, ok, err := s.db.GetCanaryRelease(ctx, "web")
		if err != nil || !ok || rel.Image != "nginx:2" || rel.Weight != 25 {
			t.Fatalf("release = %+v ok=%v err=%v", rel, ok, err)
		}
		clone, err := s.db.GetDesiredService(ctx, rel.CanaryService)
		if err != nil || clone.Image != "nginx:2" {
			t.Fatalf("clone = %+v, %v", clone, err)
		}
	}
	s.call(t, "start_canary", start, nil)
	check()

	s.call(t, "abort_canary", map[string]any{"name": "web"}, nil)
	if _, ok, err := s.db.GetCanaryRelease(ctx, "web"); err != nil || ok {
		t.Fatalf("abort left a release: ok=%v err=%v", ok, err)
	}

	s.call(t, "start_canary", start, nil)
	check()
}

// release records a succeeded deploy of web at image and returns its id and the
// pinned reference a rollback to it deploys.
func (s undoStack) release(t *testing.T, id, image, hex string) (string, string) {
	t.Helper()
	ctx := context.Background()
	svc, err := s.db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	a := store.DeployAttempt{
		ID: id, ServiceName: "web", Image: image, Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(-time.Hour),
		Snapshot:    store.NewDeployAttemptSnapshot(*svc),
		ImageDigest: "sha256:" + strings.Repeat(hex, 64), DigestReason: store.DigestReasonResolved,
	}
	if err := s.db.SaveDeployAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	ref, _ := deploy.RollbackRef(a, nil)
	return id, ref
}

// settle finishes running attempts, as no reconciler does here and a running
// one refuses the next deploy.
func (s undoStack) settle(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	attempts, err := s.db.ListDeployAttempts(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range attempts {
		if a.Status != store.DeployAttemptStatusRunning {
			continue
		}
		if err := s.db.FinishDeployAttempt(ctx, a.ID, store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
			t.Fatal(err)
		}
	}
}

func (s undoStack) serving(t *testing.T, ref string) {
	t.Helper()
	svc, err := s.db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Image != ref || svc.Port != 80 || !reflect.DeepEqual(svc.Domains, []string{undoDomain}) {
		t.Fatalf("web = image %q port %d domains %q, want image %q", svc.Image, svc.Port, svc.Domains, ref)
	}
}

// run makes web serve ref, the state a test then moves away from.
func (s undoStack) run(t *testing.T, ref string) {
	t.Helper()
	ctx := context.Background()
	svc, err := s.db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Image = ref
	if err := s.db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
}

func TestUndoRollbackApp(t *testing.T) {
	s := newUndoStack(t)
	_, oldRef := s.release(t, "dep-old", "nginx:1", "a")
	newID, newRef := s.release(t, "dep-new", "nginx:2", "b")
	s.run(t, newRef)

	s.call(t, "rollback_app", map[string]any{"name": "web", "image": oldRef}, nil)
	s.serving(t, oldRef)
	s.settle(t)

	s.call(t, "rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": newID}, nil)
	s.serving(t, newRef)
}

func TestUndoRollbackAppToDeploy(t *testing.T) {
	s := newUndoStack(t)
	oldID, oldRef := s.release(t, "dep-old", "nginx:1", "a")
	newID, newRef := s.release(t, "dep-new", "nginx:2", "b")
	s.run(t, newRef)

	s.call(t, "rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": oldID}, nil)
	s.serving(t, oldRef)
	s.settle(t)

	s.call(t, "rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": newID}, nil)
	s.serving(t, newRef)
}

func TestUndoPromoteCanary(t *testing.T) {
	digest := "sha256:" + strings.Repeat("c", 64)
	s := newUndoStack(t, undoResolver{digest: digest})
	oldID, oldRef := s.release(t, "dep-old", "nginx:1", "a")
	s.call(t, "start_canary", map[string]any{"name": "web", "image": "nginx:2", "weight": 25}, nil)

	s.call(t, "promote_canary", map[string]any{"name": "web"}, nil)
	s.serving(t, "nginx:2@"+digest)
	s.settle(t)

	s.call(t, "rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": oldID}, nil)
	s.serving(t, oldRef)
}

func TestUndoRollbackReleaseGroup(t *testing.T) {
	s := newUndoStack(t)
	ctx := context.Background()
	_, oldRef := s.release(t, "dep-old", "nginx:1", "a")
	newID, newRef := s.release(t, "dep-new", "nginx:2", "b")
	s.run(t, newRef)
	if err := s.db.SaveReleaseGroup(ctx, store.ReleaseGroup{Name: "both", Apps: []string{"web"}, HealthTimeoutSeconds: 1}); err != nil {
		t.Fatal(err)
	}
	steps, err := json.Marshal([]deploy.GroupStep{{App: "web", Image: newRef, Previous: oldRef, Deployed: newRef, Status: deploy.GroupHealthy}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.SaveReleaseGroupRun(ctx, store.ReleaseGroupRun{ID: "run1", Group: "both", Status: deploy.GroupRunFailed, Steps: string(steps), CreatedAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}

	s.call(t, "rollback_release_group", map[string]any{"name": "both", "run": "run1"}, nil)
	// The restore runs in the background; the database must outlive it.
	deadline := time.Now().Add(10 * time.Second)
	for {
		runs, err := s.db.ListReleaseGroupRuns(ctx, "both", 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) == 1 && runs[0].ID != "run1" && !runs[0].FinishedAt.IsZero() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("restore did not finish: %+v", runs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.serving(t, oldRef)
	s.settle(t)

	s.call(t, "rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": newID}, nil)
	s.serving(t, newRef)
}

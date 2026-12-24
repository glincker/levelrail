package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/scheduledtask"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// rehearsalRuntime is a runtime with isolated networks whose Exec gives one fixed result.
type rehearsalRuntime struct {
	*debugCopyRuntime
	mu       sync.Mutex
	internal map[string]bool
	joined   map[string][]string
	output   string
	exit     int
	ran      [][]string
	leaky    bool
	// nets holds the networks of each database container; stuck keeps the copy on its own.
	nets    map[string][]string
	touched []string
	stuck   bool
	rejoin  bool
	block   bool
	hostErr error
	hang    bool
	foreign map[string]string
}

// databaseNets is where the database controller puts a container: its own network, which has a way out.
func (f *rehearsalRuntime) databaseNets(id string) []string {
	if _, ok := f.nets[id]; !ok {
		f.nets[id] = []string{id + "-net"}
	}
	return f.nets[id]
}

func (f *rehearsalRuntime) Create(ctx context.Context, s docker.ContainerSpec) (string, error) {
	if f.hang {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return f.debugCopyRuntime.Create(ctx, s)
}

func (f *rehearsalRuntime) CheckHostIsolation(context.Context) error { return f.hostErr }

func (f *rehearsalRuntime) EnsureNetwork(_ context.Context, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.touched = append(f.touched, name)
	return name, nil
}

func (f *rehearsalRuntime) NetworkDisconnect(_ context.Context, network, id string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.stuck {
		f.nets[id] = slices.DeleteFunc(slices.Clone(f.databaseNets(id)), func(n string) bool { return n == network })
	}
	return nil
}

func (f *rehearsalRuntime) ListNetworksByPrefix(_ context.Context, prefix string) ([]docker.NetworkInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.NetworkInfo
	for name := range f.internal {
		if strings.HasPrefix(name, prefix) {
			out = append(out, docker.NetworkInfo{Name: name, Labels: map[string]string{appspec.InstanceLabelKey: f.foreign[name]}})
		}
	}
	return out, nil
}

func (f *rehearsalRuntime) EnsureIsolatedNetwork(_ context.Context, name string, o docker.IsolatedNetworkOptions) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.internal[name] = o.Internal && o.NoHostAccess
	return name, true, nil
}

func (f *rehearsalRuntime) NetworkConnect(_ context.Context, network, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.joined[network] = append(f.joined[network], id)
	f.nets[id] = append(slices.Clone(f.databaseNets(id)), network)
	return nil
}

func (f *rehearsalRuntime) RemoveNetwork(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.internal, name)
	return nil
}

func (f *rehearsalRuntime) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	if strings.HasPrefix(name, "db-") {
		f.mu.Lock()
		defer f.mu.Unlock()
		state := &docker.ContainerState{ID: name, Name: name, Running: true}
		for _, n := range f.databaseNets(name) {
			state.Networks = append(state.Networks, docker.ContainerNetwork{Name: n})
		}
		return state, nil
	}
	s, err := f.debugCopyRuntime.InspectByName(ctx, name)
	if s != nil {
		c := *s
		c.Networks = []docker.ContainerNetwork{{Name: f.specs[name].NetworkMode}}
		if f.leaky {
			c.Networks = append(c.Networks, docker.ContainerNetwork{Name: "bridge"})
		}
		s = &c
	}
	return s, err
}

type rehearsalExec struct {
	io.Reader
	exit int
}

func (e *rehearsalExec) Read(p []byte) (int, error) {
	n, err := e.Reader.Read(p)
	if err == io.EOF && e.exit != 0 {
		err = &docker.ExecExitError{ExitCode: e.exit}
	}
	return n, err
}
func (e *rehearsalExec) Close() error { return nil }

func (f *rehearsalRuntime) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	if strings.HasPrefix(id, "db-") {
		return nil, io.ErrUnexpectedEOF
	}
	f.ran = append(f.ran, cmd)
	if f.rejoin {
		f.mu.Lock()
		defer f.mu.Unlock()
		for id := range f.nets {
			f.nets[id] = append(f.nets[id], "bridge")
		}
	}
	if f.block {
		pr, pw := io.Pipe()
		context.AfterFunc(ctx, func() { _ = pw.CloseWithError(ctx.Err()) })
		return pr, nil
	}
	return &rehearsalExec{Reader: strings.NewReader(f.output), exit: f.exit}, nil
}

// ExecWithInput is the catalog read of the copy, which this runtime does not answer.
func (f *rehearsalRuntime) ExecWithInput(context.Context, string, []string, io.Reader) (io.ReadCloser, error) {
	return nil, io.ErrUnexpectedEOF
}

// linkSpecs resolves database references the way the application controller does.
type linkSpecs struct{ scheduledtask.SpecBuilder }

func (linkSpecs) BuildJobSpec(_ context.Context, svc *store.DesiredService, _ docker.Runtime, name string, command []string, _ *docker.Resources) (application.JobSpec, error) {
	env := map[string]string{}
	for k, v := range svc.Env {
		env[k] = v
	}
	for k, ref := range svc.DatabaseEnv {
		env[k] = "postgres://app:copypassword1@db-" + ref.Database + ":5432/app"
	}
	return application.JobSpec{Spec: docker.ContainerSpec{Name: name, Image: svc.Image, Command: command, Env: env, ExtraHosts: []string{"db-main:10.0.0.1"}}}, nil
}

type readyCloner struct{ db *store.DB }

func (c readyCloner) Run(ctx context.Context, b store.DatabaseBranch, _ string) error {
	states := []string{dbbranch.StateRequested, dbbranch.StateCloning, dbbranch.StateCredentials, dbbranch.StateVerifying, dbbranch.StateReady}
	for i := 1; i < len(states); i++ {
		if err := dbbranch.Move(ctx, c.db, b.ID, states[i-1], states[i], "", b.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func newRehearsalRouter(t *testing.T, env map[string]string) (*Router, *store.DB, *rehearsalRuntime, *http.Cookie) {
	t.Helper()
	fake := &rehearsalRuntime{
		debugCopyRuntime: &debugCopyRuntime{fakeTTYAppRuntime: newFakeTTYAppRuntime(), specs: map[string]docker.ContainerSpec{}, live: map[string]*docker.ContainerState{}},
		internal:         map[string]bool{}, joined: map[string][]string{}, nets: map[string][]string{}, foreign: map[string]string{}, output: "connected with copypassword1\nmigrated\n",
	}
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(t.Output(), nil)), testBrand(), db,
		WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }), WithBranchCloner(readyCloner{db}),
		WithScheduledTaskRunner(&scheduledtask.Runner{NamePrefix: "lr", Specs: linkSpecs{}}))
	ctx := context.Background()
	res := &store.ServiceResources{MemoryBytes: 512 << 20}
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16", Resources: res}); err != nil {
		t.Fatal(err)
	}
	// Names are unique per test because the per app slot is shared by the process.
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: rehearsalApp(t), Image: "ghcr.io/acme/web:1", Port: 3000, Env: env, Hooks: &store.ServiceHooks{PreDeploy: "npm run migrate"},
		DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "main", Field: "url"}},
	}); err != nil {
		t.Fatal(err)
	}
	return rt, db, fake, loginTestSession(t, rt, db)
}

func rehearsalApp(t *testing.T) string {
	return "app-" + strings.ToLower(strings.NewReplacer("/", "-", "_", "-").Replace(strings.TrimPrefix(t.Name(), "TestMigrationRehearsal")))
}

func runRehearsal(t *testing.T, rt *Router, c *http.Cookie, body string) migrationRehearsalResource {
	t.Helper()
	path := "/api/v1/apps/" + rehearsalApp(t) + "/migration-rehearsals"
	rec := branchDo(t, rt, c, http.MethodPost, path, body)
	var got migrationRehearsalResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusAccepted || err != nil {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	// The slot is released after the cleanup, so an idle slot means the whole run is over.
	for deadline := time.Now().Add(20 * time.Second); rehearsalSlots.holds(got.App); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("rehearsal did not finish")
		}
	}
	rec = branchDo(t, rt, c, http.MethodGet, path+"/"+got.ID, "")
	got = migrationRehearsalResource{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}
	return got
}

func TestMigrationRehearsalRunsOnIsolatedCopyAndCleansUp(t *testing.T) {
	rt, db, fake, cookie := newRehearsalRouter(t, nil)
	got := runRehearsal(t, rt, cookie, `{"image":"ghcr.io/acme/web:2"}`)
	if got.Status != store.MigrationRehearsalPassed || got.ExitCode == nil || *got.ExitCode != 0 || got.CommandSource != rehearsalSourceHook {
		t.Fatalf("result = %+v", got)
	}
	if strings.Contains(got.Output, "copypassword1") || !strings.Contains(got.Output, "migrated") {
		t.Errorf("output not masked or lost: %q", got.Output)
	}
	if len(fake.specs) != 1 || len(fake.ran) != 1 || strings.Join(fake.ran[0], " ") != "sh -c npm run migrate" {
		t.Fatalf("specs = %d, ran = %v", len(fake.specs), fake.ran)
	}
	for _, s := range fake.specs {
		if s.Image != "ghcr.io/acme/web:2" || s.Network == nil || s.NetworkMode != s.Network.Name || len(s.ExtraHosts) != 0 {
			t.Errorf("container is not isolated: %+v", s)
		}
		if peers := fake.joined[s.NetworkMode]; len(peers) != 1 || !strings.HasPrefix(peers[0], "db-rehearsal-") {
			t.Errorf("network peers = %v, want only the copy", peers)
		}
		if strings.Contains(s.Env["DATABASE_URL"], "db-main") {
			t.Error("the live address reached the container")
		}
	}
	rows, err := db.ListAllDatabaseBranches(context.Background())
	if err != nil || len(rows) != 0 || len(fake.live) != 0 || len(fake.internal) != 0 {
		t.Errorf("left behind: branches %v, containers %v, networks %v, err %v", rows, fake.live, fake.internal, err)
	}
}

func TestMigrationRehearsalFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		env        map[string]string
		leaky      bool
		stuck      bool
	}{
		{name: "live address", env: map[string]string{"REPORT": "tcp(db-main:5432)"}, want: "REPORT"},
		{name: "unknown address", env: map[string]string{"DIRECT_URL": "postgres://app@203.0.113.5/app"}, want: "DIRECT_URL"},
		{name: "second network", leaky: true, want: "the container is not isolated"},
		{name: "copy keeps its network", stuck: true, want: "the copy of the database is not isolated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, fake, cookie := newRehearsalRouter(t, tc.env)
			fake.leaky, fake.stuck = tc.leaky, tc.stuck
			got := runRehearsal(t, rt, cookie, `{}`)
			if got.Status != store.MigrationRehearsalError || !strings.Contains(got.Reason, tc.want) || len(fake.ran) != 0 {
				t.Fatalf("result = %+v, ran = %v", got, fake.ran)
			}
		})
	}
}

// controllerSpecs is the builder the control plane uses, which attaches an app's network and databases.
type controllerSpecs struct {
	scheduledtask.SpecBuilder
	db *store.DB
}

func (c controllerSpecs) BuildJobSpec(ctx context.Context, svc *store.DesiredService, rt docker.Runtime, name string, command []string, res *docker.Resources) (application.JobSpec, error) {
	return application.New(svc.Name, c.db, rt, application.WithDatabaseAttachments(c.db), application.WithNetworkPrefix("lr")).BuildJobSpec(ctx, svc, name, command, res)
}

func TestMigrationRehearsalLeavesAppNetworkAndDatabasesAlone(t *testing.T) {
	rt, db, fake, cookie := newRehearsalRouter(t, nil)
	rt.scheduledTaskRunner = &scheduledtask.Runner{NamePrefix: "lr", Specs: controllerSpecs{db: db}}
	ctx, app := context.Background(), rehearsalApp(t)
	if err := db.SaveApp(ctx, store.App{ID: "shop", Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "other", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: app, AppID: "shop", Image: "ghcr.io/acme/web:1", Port: 3000, Hooks: &store.ServiceHooks{PreDeploy: "npm run migrate"},
		DatabaseEnv: map[string]store.DatabaseEnvRef{"PGHOST": {Database: "main", Field: "host"}, "REPORT_HOST": {Database: "other", Field: "host"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceApp(ctx, app, "shop"); err != nil {
		t.Fatal(err)
	}
	if svc, err := db.GetDesiredService(ctx, app); err != nil || svc.AppID != "shop" {
		t.Fatalf("the app has no app network to stay away from: %+v %v", svc, err)
	}
	got := runRehearsal(t, rt, cookie, `{"database":"main"}`)
	if got.Status != store.MigrationRehearsalError || !strings.Contains(got.Reason, "REPORT_HOST") || strings.Contains(got.Reason, "PGHOST") || len(fake.ran) != 0 {
		t.Fatalf("another linked database was not treated as live: %+v", got)
	}
	got = runRehearsal(t, rt, cookie, `{"database":"main","skip_env":["REPORT_HOST"]}`)
	if got.Status != store.MigrationRehearsalPassed {
		t.Fatalf("result = %+v", got)
	}
	if len(fake.touched) != 0 {
		t.Errorf("app networks were set up: %v", fake.touched)
	}
	for network, peers := range fake.joined {
		if !strings.HasPrefix(network, "lr-debug-net-") || len(peers) != 1 || !strings.HasPrefix(peers[0], "db-rehearsal-") {
			t.Errorf("network %s got %v", network, peers)
		}
	}
}

func TestMigrationRehearsalRechecksIsolationAfterRun(t *testing.T) {
	rt, _, fake, cookie := newRehearsalRouter(t, nil)
	fake.rejoin = true
	got := runRehearsal(t, rt, cookie, `{}`)
	if got.Status != store.MigrationRehearsalError || !strings.Contains(got.Reason, "not isolated") || len(fake.ran) != 1 {
		t.Fatalf("result = %+v, ran = %v", got, fake.ran)
	}
}

func TestMigrationRehearsalStopsCommandWhenCopyIsAttached(t *testing.T) {
	rt, _, fake, cookie := newRehearsalRouter(t, nil)
	// The command never ends by itself, so only the watch can stop it before the time limit.
	fake.rejoin, fake.block = true, true
	got := runRehearsal(t, rt, cookie, `{}`)
	if got.Status != store.MigrationRehearsalError || !strings.Contains(got.Reason, "not isolated") || len(fake.ran) != 1 || len(fake.live) != 0 {
		t.Fatalf("result = %+v, ran = %v, live = %v", got, fake.ran, fake.live)
	}
}

func TestMigrationRehearsalRefusesEngineWithoutHostIsolation(t *testing.T) {
	rt, db, fake, cookie := newRehearsalRouter(t, nil)
	for want, err := range map[int]error{http.StatusNotImplemented: docker.ErrHostIsolationUnsupported, http.StatusBadGateway: io.ErrUnexpectedEOF} {
		fake.hostErr = err
		if rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/"+rehearsalApp(t)+"/migration-rehearsals", `{}`); rec.Code != want {
			t.Errorf("%v = %d %s, want %d", err, rec.Code, rec.Body, want)
		}
	}
	if rows, err := db.ListAllDatabaseBranches(context.Background()); err != nil || len(rows) != 0 {
		t.Errorf("a refused rehearsal copied the database: %v %v", rows, err)
	}
}

func TestMigrationRehearsalAuditsAndMasksCommand(t *testing.T) {
	rt, db, _, cookie := newRehearsalRouter(t, map[string]string{"API_TOKEN": "tok-value-12345"})
	rt.auditLog = db
	got := runRehearsal(t, rt, cookie, `{"command":"psql postgres://app:inlinepw99@h/app -c x --t tok-value-12345"}`)
	if got.Status != store.MigrationRehearsalPassed || !strings.Contains(got.Command, "psql") ||
		strings.Contains(got.Command, "inlinepw99") || strings.Contains(got.Command, "tok-value-12345") {
		t.Fatalf("stored command = %q, status %s", got.Command, got.Status)
	}
	entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, e := range entries {
		if strings.Contains(e.Detail, "psql") || strings.Contains(e.Detail, "inlinepw99") {
			t.Errorf("the command is in the audit log: %s", e.Detail)
		}
		if strings.Contains(e.Detail, got.ID) {
			seen[e.Action]++
		}
	}
	if seen["app.migration_rehearsal.start"] != 1 || seen["app.migration_rehearsal.finish"] != 1 {
		t.Errorf("audit entries = %v", seen)
	}
}

func TestMigrationRehearsalSweepKeepsActiveRunsAndRemovesLeftovers(t *testing.T) {
	rt, db, fake, _ := newRehearsalRouter(t, nil)
	ctx, app := context.Background(), rehearsalApp(t)
	if err := db.CreateMigrationRehearsal(ctx, store.MigrationRehearsal{ID: "rehaaaaaaaaaaaa", AppName: app, Status: store.MigrationRehearsalRunning, CreatedAt: "2026-01-01T00:00:00.000Z"}, 5); err != nil {
		t.Fatal(err)
	}
	const active, leftover, foreign = "lr-debug-net-aaaaaaaaaaaa", "lr-debug-net-bbbbbbbbbbbb", "lr-debug-net-cccccccccccc"
	fake.internal = map[string]bool{active: true, leftover: true, foreign: true, "lr-debug-net-work": true}
	fake.foreign[foreign] = "another-instance"
	if err := db.UpdateServiceEgressPolicy(ctx, app, &store.ServiceEgressPolicy{Mode: store.EgressModeAllowlist}); err != nil {
		t.Fatal(err)
	}
	for id, rehearsal := range map[string]string{"dbgaaaaaaaaaaaa": "rehaaaaaaaaaaaa", "dbgdddddddddddd": ""} {
		name := "lr-debug-" + app + "-" + id
		labels := map[string]string{
			scheduledtask.DebugCopyIDLabel: id, scheduledtask.DebugCopyAppLabel: app,
			scheduledtask.DebugCopyExpiresLabel: strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
		}
		if svc, err := db.GetDesiredService(ctx, app); err == nil {
			labels[appspec.IncarnationLabelKey] = svc.Incarnation
		}
		if rehearsal != "" {
			labels[scheduledtask.RehearsalLabel] = rehearsal
		}
		fake.live[name] = &docker.ContainerState{ID: name, Name: name, Running: true, Created: time.Now(), Labels: labels}
	}
	left, err := rt.SweepDebugCopies(ctx, time.Now())
	if err != nil || left != 2 {
		t.Errorf("left = %d, err %v; want the active container and network", left, err)
	}
	if _, ok := fake.internal[leftover]; ok || len(fake.internal) != 3 {
		t.Errorf("networks after the sweep = %v", fake.internal)
	}
	if _, ok := fake.live["lr-debug-"+app+"-dbgaaaaaaaaaaaa"]; !ok || len(fake.live) != 1 {
		t.Errorf("an outbound policy must end debug copies but not rehearsals: %v", fake.live)
	}
}

func TestMigrationRehearsalEndsAtTotalTimeout(t *testing.T) {
	rt, db, fake, cookie := newRehearsalRouter(t, nil)
	fake.hang = true
	ctx, app := context.Background(), rehearsalApp(t)
	if rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/main/branches", `{"name":"rehearsal-aaaaaaaaaaaa","mode":"full","ttl":"1h"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("branch = %d %s", rec.Code, rec.Body)
	}
	row := store.MigrationRehearsal{ID: "rehaaaaaaaaaaaa", AppName: app, DatabaseName: "main", BranchName: "rehearsal-aaaaaaaaaaaa", Status: store.MigrationRehearsalCopying, CreatedAt: "2026-01-01T00:00:00.000Z"}
	if err := db.CreateMigrationRehearsal(ctx, row, 5); err != nil {
		t.Fatal(err)
	}
	svc, err := db.GetDesiredService(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	job := &rehearsalJob{
		rt: rt, store: db, builder: rt.scheduledTaskRunner.(debugCopyBuilder), runtime: fake, isolator: fake, row: row, copyID: "dbgaaaaaaaaaaaa",
		service: rehearsalService(*svc, "main", row.BranchName), argv: []string{"true"}, timeout: time.Minute, total: 4 * time.Second,
	}
	job.run(ctx)
	got, err := db.GetMigrationRehearsal(ctx, app, row.ID)
	if err != nil || got.Status != store.MigrationRehearsalError || !strings.Contains(got.Reason, "did not finish within") || got.FinishedAt == "" {
		t.Fatalf("result = %+v, %v", got, err)
	}
	if len(fake.internal) != 0 {
		t.Errorf("networks left: %v", fake.internal)
	}
}

func TestMigrationRehearsalReportsExitCode(t *testing.T) {
	rt, _, fake, cookie := newRehearsalRouter(t, map[string]string{"DIRECT_URL": "postgres://app@203.0.113.5/app", "DB_NAME": "app"})
	fake.exit = 3
	got := runRehearsal(t, rt, cookie, `{"skip_env":["DIRECT_URL"],"command":"./migrate"}`)
	if got.Status != store.MigrationRehearsalFailed || got.ExitCode == nil || *got.ExitCode != 3 || got.CommandSource != rehearsalSourceRequest {
		t.Fatalf("result = %+v", got)
	}
}

// Root on the app is not enough: the copy needs the database right, the exec setting and the approval gate.
func TestMigrationRehearsalGates(t *testing.T) {
	rt, db, _, _ := newRehearsalRouter(t, nil)
	ctx, app := context.Background(), rehearsalApp(t)
	path := "/api/v1/apps/" + app + "/migration-rehearsals"
	denied := seedMatrixToken(t, db, "rehearse-db-denied", []string{AbilityRoot})
	attachTestPolicy(t, db, "rehearse-deny", "Deny", "*", "database:main", store.PrincipalTypeToken, "rehearse-db-denied")
	deploy := seedMatrixToken(t, db, "rehearse-deploy", []string{AbilityRead, AbilityDeploy})
	root := seedMatrixToken(t, db, "rehearse-root", []string{AbilityRoot})
	as := func(tok string) func(*http.Request) {
		return func(r *http.Request) {
			bearer(tok)(r)
			r.Body, r.ContentLength = io.NopCloser(strings.NewReader("{}")), 2
		}
	}
	for name, tc := range map[string]struct {
		tok  string
		want int
	}{"database denied": {denied, http.StatusForbidden}, "deploy ability": {deploy, http.StatusForbidden}} {
		if got := matrixDo(rt, http.MethodPost, path, as(tc.tok)); got != tc.want {
			t.Errorf("%s = %d, want %d", name, got, tc.want)
		}
	}
	if err := db.SetServiceExecEnabled(ctx, app, false); err != nil {
		t.Fatal(err)
	}
	if got := matrixDo(rt, http.MethodPost, path, as(root)); got != http.StatusForbidden {
		t.Errorf("exec off = %d, want 403", got)
	}
	if rows, err := db.ListAllDatabaseBranches(ctx); err != nil || len(rows) != 0 {
		t.Errorf("a refused rehearsal copied the database: %v %v", rows, err)
	}
}

func TestMigrationRehearsalProtectedEnvironmentRefusesNewImage(t *testing.T) {
	rt, db, _, cookie := newRehearsalRouter(t, nil)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env-prod", ProjectID: "p1", Name: "production", Protected: true, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, rehearsalApp(t), "env-prod"); err != nil {
		t.Fatal(err)
	}
	rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/"+rehearsalApp(t)+"/migration-rehearsals", `{"image":"ghcr.io/acme/web:2"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "protected environment") {
		t.Fatalf("new image = %d %s", rec.Code, rec.Body)
	}
}

func TestMigrationRehearsalHostToken(t *testing.T) {
	for v, want := range map[string]bool{"db-main": true, "postgres://a@DB-MAIN:5432/x": true, "db-main-2:5432": false, "my-db-main": false, "db-main-2,db-main": true} {
		if got := hasHostToken(v, []string{"db-main"}); got != want {
			t.Errorf("hasHostToken(%q) = %v", v, got)
		}
	}
}

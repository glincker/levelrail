package deployurls

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeStore struct {
	services []store.DesiredService
	attempts map[string][]store.DeployAttempt
	pins     map[string][]store.RollbackPin
	rows     map[string]store.DeployURL
	sleep    map[string]int
	hold     map[string]bool
	asleep   map[string]bool
	saves    []string
	pages    int
}

func newFake() *fakeStore {
	return &fakeStore{
		attempts: map[string][]store.DeployAttempt{},
		pins:     map[string][]store.RollbackPin{},
		rows:     map[string]store.DeployURL{},
		sleep:    map[string]int{},
		hold:     map[string]bool{},
		asleep:   map[string]bool{},
	}
}

func (f *fakeStore) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return append([]store.DesiredService(nil), f.services...), nil
}

// Save mirrors the real store: it never writes the suspended flag.
func (f *fakeStore) SaveDesiredService(_ context.Context, svc store.DesiredService) error {
	for i := range f.services {
		if f.services[i].Name == svc.Name {
			svc.Suspended = f.services[i].Suspended
			f.services[i] = svc
			return nil
		}
	}
	svc.Suspended = false
	f.services = append(f.services, svc)
	return nil
}

// SaveSuspended mirrors the real store: the row exists suspended from its first write.
func (f *fakeStore) SaveSuspendedDesiredService(ctx context.Context, svc store.DesiredService) error {
	_ = f.SaveDesiredService(ctx, svc)
	for i := range f.services {
		if f.services[i].Name == svc.Name {
			f.services[i].Suspended = true
		}
	}
	f.saves = append(f.saves, svc.Name)
	return nil
}

// ListAppSleep mirrors the real store: only rows with sleeping enabled.
func (f *fakeStore) ListAppSleep(context.Context) ([]store.AppSleep, error) {
	var out []store.AppSleep
	for name, m := range f.sleep {
		if m > 0 {
			out = append(out, store.AppSleep{ServiceName: name, IdleMinutes: m})
		}
	}
	return out, nil
}

func (f *fakeStore) DeleteAppSleep(_ context.Context, name string) error {
	delete(f.sleep, name)
	delete(f.hold, name)
	delete(f.asleep, name)
	return nil
}

func (f *fakeStore) DeleteAppSleepIfOrphan(ctx context.Context, name string) error {
	for _, svc := range f.services {
		if svc.Name == name {
			return nil
		}
	}
	return f.DeleteAppSleep(ctx, name)
}

// ListDeployAttemptsPage mirrors the real store: newest first, no snapshots.
func (f *fakeStore) ListDeployAttemptsPage(_ context.Context, name string, after *store.DeployAttemptKey, limit int) ([]store.DeployAttempt, error) {
	f.pages++
	all := slices.Clone(f.attempts[name])
	slices.SortStableFunc(all, func(a, b store.DeployAttempt) int { return b.StartedAt.Compare(a.StartedAt) })
	var out []store.DeployAttempt
	for _, a := range all {
		if len(out) == limit {
			break
		}
		if after != nil && store.KeyOf(a).StartedAt >= after.StartedAt {
			continue
		}
		a.Snapshot = store.DeployAttempt{}.Snapshot
		out = append(out, a)
	}
	return out, nil
}

func (f *fakeStore) GetDeployAttempt(_ context.Context, id string) (*store.DeployAttempt, error) {
	for _, list := range f.attempts {
		for _, a := range list {
			if a.ID == id {
				return &a, nil
			}
		}
	}
	return nil, store.ErrDeployAttemptNotFound
}

func (f *fakeStore) ListRollbackPins(_ context.Context, name string) ([]store.RollbackPin, error) {
	return f.pins[name], nil
}

func (f *fakeStore) SetAppSleepIdle(_ context.Context, name string, minutes int, _ time.Time) error {
	f.sleep[name] = minutes
	return nil
}

func (f *fakeStore) SetAppSleepHold(_ context.Context, name string, hold bool, _ time.Time) error {
	f.hold[name] = hold
	return nil
}

func (f *fakeStore) SetAppSleeping(_ context.Context, name string, sleeping bool, _ time.Time) error {
	f.asleep[name] = sleeping
	return nil
}

func (f *fakeStore) ListDeployURLs(_ context.Context, app string) ([]store.DeployURL, error) {
	var out []store.DeployURL
	for _, r := range f.rows {
		if app == "" || r.AppName == app {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) SaveDeployURL(_ context.Context, u store.DeployURL) error {
	f.rows[u.ServiceName] = u
	return nil
}

func (f *fakeStore) DeleteDeployURL(_ context.Context, name string) error {
	delete(f.rows, name)
	return nil
}

func (f *fakeStore) remove(_ context.Context, name string) error {
	for i := range f.services {
		if f.services[i].Name == name {
			f.services = append(f.services[:i], f.services[i+1:]...)
			break
		}
	}
	// Mirrors the real delete, which clears the sleep setting with the service.
	_ = f.DeleteAppSleep(context.Background(), name)
	return nil
}

var t0 = time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)

func attempt(i int, status, sha string) store.DeployAttempt {
	return store.DeployAttempt{
		ID: "da_" + sha + strconv.Itoa(i), ServiceName: "web", Image: "web:" + sha, CommitSHA: sha,
		Status: status, StartedAt: t0.Add(time.Duration(i) * time.Hour),
		ImageDigest: "sha256:" + sha, DigestReason: store.DigestReasonResolved,
		RolloutState: store.RolloutStateSuperseded,
	}
}

func TestPlan(t *testing.T) {
	app := store.DesiredService{Name: "web", Image: "web:ccccccc"}
	attempts := []store.DeployAttempt{
		attempt(1, store.DeployAttemptStatusSucceeded, "aaaaaaa"),
		attempt(2, store.DeployAttemptStatusFailed, "bbbbbbb"),
		attempt(3, store.DeployAttemptStatusSucceeded, "ccccccc"),
		attempt(4, store.DeployAttemptStatusSucceeded, "ccccccc"),
		attempt(5, store.DeployAttemptStatusSucceeded, "ddddddd"),
	}
	unsafe := attempt(6, store.DeployAttemptStatusSucceeded, "eeeeeee")
	unsafe.ImageDigest, unsafe.DigestReason = "", ""

	tests := []struct {
		name     string
		attempts []store.DeployAttempt
		keep     int
		want     []string
	}{
		{"newest first, failures skipped, same commit deduped", attempts, 3, []string{"web-ddddddd", "web-ccccccc", "web-aaaaaaa"}},
		{"cap applies", attempts, 1, []string{"web-ddddddd"}},
		{"disabled", attempts, 0, nil},
		{"content that cannot be redeployed is skipped", append([]store.DeployAttempt{unsafe}, attempts[:1]...), 3, []string{"web-aaaaaaa"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, w := range Plan(app, tc.attempts, nil, tc.keep) {
				got = append(got, w.ServiceName)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestPlanMarksLive(t *testing.T) {
	app := store.DesiredService{Name: "web", Image: "web:ddddddd"}
	got := Plan(app, []store.DeployAttempt{attempt(5, store.DeployAttemptStatusSucceeded, "ddddddd")}, nil, 3)
	if len(got) != 1 || !got[0].Live {
		t.Fatalf("plan = %+v, want the live attempt flagged", got)
	}
}

func TestSyncRetention(t *testing.T) {
	f := newFake()
	f.services = []store.DesiredService{{Name: "web", Image: "web:ccccccc", Port: 80}}
	f.attempts["web"] = []store.DeployAttempt{
		attempt(1, store.DeployAttemptStatusSucceeded, "aaaaaaa"),
		attempt(2, store.DeployAttemptStatusSucceeded, "bbbbbbb"),
		attempt(3, store.DeployAttemptStatusSucceeded, "ccccccc"),
	}
	nudged := 0
	s := &Syncer{
		Store: f, Config: Config{Keep: 3, IdleMinutes: 5, Interval: time.Minute, MaxCopies: 2, Mode: ModePublic},
		HostFor: func(_ context.Context, name string) string { return name + ".apps.example.com" },
		Remove:  f.remove, Nudge: func() { nudged++ }, Now: func() time.Time { return t0 },
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	ctx := context.Background()

	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.rows) != 2 || f.rows["web-aaaaaaa"].Host != "web-aaaaaaa.apps.example.com" || f.rows["web-ccccccc"].AppName != "" {
		t.Fatalf("rows = %+v, want old deploys only, the live one has no retained service", f.rows)
	}
	var clone store.DesiredService
	for _, svc := range f.services {
		if svc.Name == "web-aaaaaaa" {
			clone = svc
		}
	}
	if clone.Image != "web:aaaaaaa@sha256:aaaaaaa" || len(clone.Volumes) != 0 || clone.Replicas != 1 || clone.Domains[0] != "web-aaaaaaa.apps.example.com" {
		t.Fatalf("clone = %+v", clone)
	}
	if f.sleep["web-aaaaaaa"] != 5 || !f.hold["web-aaaaaaa"] {
		t.Fatalf("sleep = %v hold = %v, want idle 5 with held requests", f.sleep, f.hold)
	}
	if nudged != 1 {
		t.Fatalf("nudged = %d, want 1", nudged)
	}

	if err := s.Sync(ctx); err != nil || nudged != 1 || len(f.services) != 3 {
		t.Fatalf("second pass must change nothing: err=%v nudged=%d services=%d", err, nudged, len(f.services))
	}

	f.attempts["web"] = append(f.attempts["web"], attempt(4, store.DeployAttemptStatusSucceeded, "ddddddd"))
	f.services[0].Image = "web:ddddddd"
	s.Config.Keep = 2
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.rows["web-aaaaaaa"]; ok {
		t.Fatalf("rows = %+v, the oldest deploy must fall out of the window", f.rows)
	}
	if _, ok := f.rows["web-ccccccc"]; !ok {
		t.Fatalf("rows = %+v, the superseded deploy must get its URL", f.rows)
	}

	f.services = f.services[:1]
	s.Config.Keep = 0
	if err := s.Sync(ctx); err != nil || len(f.rows) != 0 {
		t.Fatalf("keep 0 must clear every row: err=%v rows=%+v", err, f.rows)
	}
}

var dflt = Config{Keep: 3, IdleMinutes: 5, Interval: time.Minute, MaxCopies: 1, MinFreeMB: 1024, MaxMemPct: 25, Mode: ModePrivate}

func withKeep(c Config, n int) Config { c.Keep = n; return c }

func TestConfigFromEnv(t *testing.T) {
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	tests := []struct {
		name string
		env  map[string]string
		want Config
	}{
		{"defaults", nil, dflt},
		{"keep zero disables", map[string]string{EnvKeep: "0"}, withKeep(dflt, 0)},
		{"malformed falls back", map[string]string{EnvKeep: "x", EnvIdleMinutes: "-1", EnvInterval: "soon"}, dflt},
		{"custom", map[string]string{EnvKeep: "5", EnvIdleMinutes: "9", EnvInterval: "30s", EnvMaxCopies: "2", EnvMinFreeMemoryMB: "512", EnvMaxMemoryPercent: "10"}, Config{Keep: 5, IdleMinutes: 9, Interval: 30 * time.Second, MaxCopies: 2, MinFreeMB: 512, MaxMemPct: 10, Mode: ModePrivate}},
	}
	for _, tc := range tests {
		if got := ConfigFromEnv(get(tc.env)); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestCloneDropsHostBindings(t *testing.T) {
	hp := 8080
	app := store.DesiredService{Name: "vpn", Image: "vpn:ddddddd", HostPort: &hp,
		PublishedPorts: []store.PublishedPort{{ContainerPort: 51820, HostPort: 51820, Protocol: "udp"}}}
	w := Plan(app, []store.DeployAttempt{attempt(5, store.DeployAttemptStatusSucceeded, "ddddddd")}, nil, 3)
	if len(w) != 1 {
		t.Fatalf("plan = %+v, want one retained deploy", w)
	}
	svc := Clone(app, w[0], "d5.example.test", nil)
	if svc.HostPort != nil || len(svc.PublishedPorts) != 0 {
		t.Fatalf("clone host_port = %v, published_ports = %+v, want neither", svc.HostPort, svc.PublishedPorts)
	}
}

func newSyncer(f *fakeStore, cfg Config) *Syncer {
	return &Syncer{
		Store: f, Config: cfg, Mode: func(context.Context) string { return ModePublic },
		HostFor: func(_ context.Context, name string) string { return name + ".apps.example.com" },
		Remove:  f.remove, Now: func() time.Time { return t0 },
		HostMemory: func() (int64, int64, error) { return 8 << 30, 6 << 30, nil },
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func fourDeploys(f *fakeStore, app store.DesiredService) {
	f.services = []store.DesiredService{app}
	f.attempts["web"] = []store.DeployAttempt{
		attempt(1, store.DeployAttemptStatusSucceeded, "aaaaaaa"),
		attempt(2, store.DeployAttemptStatusSucceeded, "bbbbbbb"),
		attempt(3, store.DeployAttemptStatusSucceeded, "ccccccc"),
		attempt(4, store.DeployAttemptStatusSucceeded, "ddddddd"),
	}
}

func copyCount(f *fakeStore) int { return len(f.rows) }

// However many deploys pass, an app keeps at most MaxCopies older releases, born asleep.
func TestSync_AtMostOneCopyAndBornAsleep(t *testing.T) {
	f := newFake()
	fourDeploys(f, store.DesiredService{Name: "web", Image: "web:ddddddd", Port: 80})
	s := newSyncer(f, dflt)
	for i := 0; i < 4; i++ {
		if err := s.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		if copyCount(f) != 1 {
			t.Fatalf("pass %d: %d copies, want 1", i, copyCount(f))
		}
	}
	for name := range f.rows {
		if !f.asleep[name] {
			t.Errorf("%s was not created asleep", name)
		}
		for _, svc := range f.services {
			if svc.Name == name && !svc.Suspended {
				t.Errorf("%s is not suspended at birth", name)
			}
		}
	}
}

// Apps that own data or a host port get no copy: it would run on an empty volume.
func TestSync_StatefulAppGetsNoCopies(t *testing.T) {
	hp := 25565
	cases := map[string]store.DesiredService{
		"volume":   {Name: "web", Image: "web:ddddddd", Volumes: []store.ServiceVolume{{Name: "world"}}},
		"bind":     {Name: "web", Image: "web:ddddddd", BindMounts: []store.ServiceBindMount{{HostPath: "/srv/data"}}},
		"hostport": {Name: "web", Image: "web:ddddddd", HostPort: &hp},
	}
	for name, app := range cases {
		f := newFake()
		fourDeploys(f, app)
		if err := newSyncer(f, dflt).Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		if copyCount(f) != 0 || len(f.services) != 1 {
			t.Errorf("%s: rows=%d services=%d, want no copies", name, copyCount(f), len(f.services))
		}
	}
}

// Existing copies of an app that became stateful, or beyond the cap, are removed.
func TestSync_ExistingExtraCopiesRemoved(t *testing.T) {
	f := newFake()
	fourDeploys(f, store.DesiredService{Name: "web", Image: "web:ddddddd", Port: 80})
	s := newSyncer(f, withKeep(dflt, 4))
	s.Config.MaxCopies = 3
	if err := s.Sync(context.Background()); err != nil || copyCount(f) != 3 {
		t.Fatalf("setup: err=%v copies=%d", err, copyCount(f))
	}
	s.Config.MaxCopies = 1
	if err := s.Sync(context.Background()); err != nil || copyCount(f) != 1 {
		t.Fatalf("cap: err=%v copies=%d, want 1", err, copyCount(f))
	}
}

// A fresh syncer (control plane restart) removes the copies of an app deleted meanwhile.
func TestSync_DeletedAppCopiesRemovedAfterRestart(t *testing.T) {
	f := newFake()
	fourDeploys(f, store.DesiredService{Name: "web", Image: "web:ddddddd", Port: 80})
	if err := newSyncer(f, dflt).Sync(context.Background()); err != nil || copyCount(f) != 1 {
		t.Fatalf("setup: err=%v copies=%d", err, copyCount(f))
	}
	f.services = f.services[1:]
	var removed []string
	s := newSyncer(f, dflt)
	s.Remove = func(ctx context.Context, name string) error {
		removed = append(removed, name)
		return f.remove(ctx, name)
	}
	if err := s.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if copyCount(f) != 0 || len(removed) != 1 || len(f.services) != 0 {
		t.Fatalf("rows=%d removed=%v services=%d, want all gone", copyCount(f), removed, len(f.services))
	}
}

func TestSync_MemoryGuard(t *testing.T) {
	big := &store.ServiceResources{MemoryBytes: 3 << 30}
	cases := []struct {
		name  string
		app   store.DesiredService
		avail int64
		want  int
	}{
		{"plenty", store.DesiredService{Name: "web", Image: "web:ddddddd"}, 6 << 30, 1},
		{"low available memory", store.DesiredService{Name: "web", Image: "web:ddddddd"}, 512 << 20, 0},
		{"limit above host share", store.DesiredService{Name: "web", Image: "web:ddddddd", Resources: big}, 6 << 30, 0},
	}
	for _, tc := range cases {
		f := newFake()
		fourDeploys(f, tc.app)
		s := newSyncer(f, dflt)
		avail := tc.avail
		s.HostMemory = func() (int64, int64, error) { return 8 << 30, avail, nil }
		if err := s.Sync(context.Background()); err != nil || copyCount(f) != tc.want {
			t.Errorf("%s: err=%v copies=%d, want %d", tc.name, err, copyCount(f), tc.want)
		}
	}
}

// Sleep rows left by older deletes (service gone) are cleared, live ones kept.
func TestSync_PrunesOrphanSleepRows(t *testing.T) {
	f := newFake()
	f.services = []store.DesiredService{{Name: "web", Image: "web:ddddddd", Port: 80}}
	f.sleep["web"] = 5
	f.sleep["ngx-dep1234567"] = 5
	f.sleep["minecraft-abc-dep1"] = 5
	if err := newSyncer(f, dflt).Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.sleep["web"]; !ok {
		t.Error("sleep row of an existing service was pruned")
	}
	for _, name := range []string{"ngx-dep1234567", "minecraft-abc-dep1"} {
		if _, ok := f.sleep[name]; ok {
			t.Errorf("orphan sleep row %s survived", name)
		}
	}
}

// Deleting the app removes its copies and their sleep rows, nothing is listed as awake.
func TestSync_DeletedAppLeavesNoSleepRows(t *testing.T) {
	f := newFake()
	fourDeploys(f, store.DesiredService{Name: "web", Image: "web:ddddddd", Port: 80})
	s := newSyncer(f, dflt)
	if err := s.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.services = nil
	if err := s.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.rows) != 0 || len(f.sleep) != 0 {
		t.Errorf("rows=%d sleep=%d, want none", len(f.rows), len(f.sleep))
	}
}

// A copy is written suspended in one call and never passes through a running state.
func TestSync_CopyBornSuspendedInOneWrite(t *testing.T) {
	f := newFake()
	fourDeploys(f, store.DesiredService{Name: "web", Image: "web:ddddddd", Port: 80})
	if err := newSyncer(f, dflt).Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.saves) != 1 {
		t.Fatalf("suspended saves = %v, want one", f.saves)
	}
	for _, svc := range f.services {
		if svc.Name == f.saves[0] && !svc.Suspended {
			t.Error("copy not suspended after its only write")
		}
	}
}

func TestSyncNoHostCreatesNoCopy(t *testing.T) {
	f := newFake()
	f.services = []store.DesiredService{{Name: "web", Image: "web:ccccccc", Port: 80}}
	f.attempts["web"] = []store.DeployAttempt{
		attempt(1, store.DeployAttemptStatusSucceeded, "aaaaaaa"),
		attempt(2, store.DeployAttemptStatusSucceeded, "ccccccc"),
	}
	s := &Syncer{
		Store: f, Config: Config{Keep: 3, IdleMinutes: 5, Interval: time.Minute, MaxCopies: 2, Mode: ModePublic},
		HostFor: func(context.Context, string) string { return "" },
		Remove:  f.remove, Nudge: func() {}, Now: func() time.Time { return t0 },
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := s.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.rows) != 0 || len(f.services) != 1 || len(f.services[0].Domains) != 0 {
		t.Fatalf("rows = %+v services = %+v, want no copy and no domain", f.rows, f.services)
	}
}

func urlCopiesSyncer(f *fakeStore, stored *string, hostCalls *int) *Syncer {
	s := newSyncer(f, withKeep(dflt, 3))
	s.Mode = func(context.Context) string { return *stored }
	s.HostFor = func(_ context.Context, name string) string {
		*hostCalls++
		return name + ".apps.example.com"
	}
	return s
}

func urlCopiesFixture() *fakeStore {
	f := newFake()
	f.services = []store.DesiredService{{Name: "web", Image: "web:ccccccc", Port: 80}}
	f.attempts["web"] = []store.DeployAttempt{
		attempt(1, store.DeployAttemptStatusSucceeded, "aaaaaaa"),
		attempt(3, store.DeployAttemptStatusSucceeded, "ccccccc"),
	}
	return f
}

func copyOf(f *fakeStore) store.DesiredService {
	for _, svc := range f.services {
		if svc.Name == "web-aaaaaaa" {
			return svc
		}
	}
	return store.DesiredService{}
}

// Private mode must create the copy with no domain, so the ingress has no route
// and no certificate order to make for it, while it is still born asleep.
func TestURLCopiesPrivateCreatesNoPublicHost(t *testing.T) {
	f := urlCopiesFixture()
	stored, hostCalls := "", 0
	s := urlCopiesSyncer(f, &stored, &hostCalls)
	ctx := context.Background()

	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	c := copyOf(f)
	if c.Name == "" || len(c.Domains) != 0 {
		t.Fatalf("copy = %+v, want a copy with no domains", c)
	}
	if hostCalls != 0 || f.rows["web-aaaaaaa"].Host != "" {
		t.Fatalf("hostCalls = %d row = %+v, private mode must not form a host", hostCalls, f.rows["web-aaaaaaa"])
	}
	if err := s.Sync(ctx); err != nil || len(f.services) != 2 {
		t.Fatalf("second pass: err=%v services=%d, want no change", err, len(f.services))
	}
}

func TestURLCopiesModeSwitch(t *testing.T) {
	f := urlCopiesFixture()
	stored, hostCalls := "public", 0
	s := urlCopiesSyncer(f, &stored, &hostCalls)
	ctx := context.Background()

	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if c := copyOf(f); len(c.Domains) != 1 {
		t.Fatalf("public copy = %+v, want routed", c)
	}

	stored = "private"
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if c := copyOf(f); len(c.Domains) != 0 || f.rows["web-aaaaaaa"].Host != "" {
		t.Fatalf("private copy = %+v row = %+v, want unrouted", c, f.rows["web-aaaaaaa"])
	}

	stored = "public"
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if c := copyOf(f); len(c.Domains) != 1 || f.rows["web-aaaaaaa"].Host == "" {
		t.Fatalf("reopened copy = %+v row = %+v, want routed again", c, f.rows["web-aaaaaaa"])
	}

	stored = "off"
	if err := s.Sync(ctx); err != nil || len(f.rows) != 0 {
		t.Fatalf("off must remove copies: err=%v rows=%+v", err, f.rows)
	}

	stored = "bogus"
	if got := s.effectiveMode(ctx); got != ModePrivate {
		t.Fatalf("invalid stored value fell back to %q, want the env seed", got)
	}
}

// A deploy whose image never pulled keeps the status written at trigger time; it
// must not get a retained copy, which would show up as a service nobody created.
func TestSyncNeverServedDeployGetsNoCopy(t *testing.T) {
	f := urlCopiesFixture()
	a := attempt(2, store.DeployAttemptStatusSucceeded, "")
	a.ID, a.Image, a.ImageDigest, a.RolloutState = "dep_kaa9zz", "web:bad", "sha256:bad", ""
	f.attempts["web"] = append(f.attempts["web"], a)
	stored, hostCalls := "", 0
	if err := urlCopiesSyncer(f, &stored, &hostCalls).Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.rows["web-depkaa9"]; ok || len(f.rows) != 1 {
		t.Fatalf("rows = %+v, want only the copy of the deploy that served", f.rows)
	}
}

func TestPlanNewestPages(t *testing.T) {
	app := store.DesiredService{Name: "web", Image: "web:old0000"}
	long := make([]store.DeployAttempt, 0, 3*attemptPage)
	for i := range 3 * attemptPage {
		long = append(long, attempt(i, store.DeployAttemptStatusSucceeded, fmt.Sprintf("%07d", i)))
	}
	oldLive := []store.DeployAttempt{attempt(0, store.DeployAttemptStatusSucceeded, "old0000")}
	for i := 1; i <= 2*attemptPage; i++ {
		oldLive = append(oldLive, attempt(i, store.DeployAttemptStatusFailed, "fff0000"))
	}
	for _, tc := range []struct {
		name            string
		history         []store.DeployAttempt
		pages, wantedIn int
	}{
		{"long history reads one page", long, 1, 3},
		{"old live release is still found", oldLive, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			f.attempts["web"] = tc.history
			s := &Syncer{Store: f, Config: Config{Keep: 3}}
			got, err := s.planNewest(context.Background(), app, nil)
			if err != nil {
				t.Fatal(err)
			}
			if f.pages != tc.pages || len(got) != tc.wantedIn {
				t.Fatalf("pages = %d, wanted = %d, want %d and %d", f.pages, len(got), tc.pages, tc.wantedIn)
			}
		})
	}
}

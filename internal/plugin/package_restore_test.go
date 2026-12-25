package plugin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// deadCtxStore refuses a dead context the way a database does.
type deadCtxStore struct {
	*memStore
	restoreErr error
}

func (s *deadCtxStore) ListPlugins(ctx context.Context) ([]Record, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return s.memStore.ListPlugins(ctx)
}

func (s *deadCtxStore) GetPlugin(ctx context.Context, name string) (Record, error) {
	if ctx.Err() != nil {
		return Record{}, ctx.Err()
	}
	return s.memStore.GetPlugin(ctx, name)
}

func (s *deadCtxStore) SwapPlugin(ctx context.Context, old, next Record) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if s.restoreErr != nil && next.Version == "1.0.0" {
		return false, s.restoreErr
	}
	return s.memStore.SwapPlugin(ctx, old, next)
}

func (s *deadCtxStore) DeletePlugin(ctx context.Context, name string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.memStore.DeletePlugin(ctx, name)
}

func (s *deadCtxStore) RemoveKey(ctx context.Context, id string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.memStore.RemoveKey(ctx, id)
}

// hookDocker runs onCreate for the image pinned to digest.
type hookDocker struct {
	*fakeDocker
	digest   string
	onCreate func(ctx context.Context) error
}

func (d *hookDocker) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	if strings.HasSuffix(spec.Image, d.digest) {
		if err := d.onCreate(ctx); err != nil {
			return "", err
		}
	}
	return d.fakeDocker.Create(ctx, spec)
}

func slowPull(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

type failActionAudit struct {
	*memAudit
	action string
}

func (a failActionAudit) Record(ctx context.Context, e AuditEvent) error {
	if e.Action == a.action {
		return errBoom
	}
	return a.memAudit.Record(ctx, e)
}

// updateFixture has 1.0.0 installed and running, and returns the request that updates it to 2.0.0.
func updateFixture(t *testing.T, extraV1 string) (*marketFixture, *deadCtxStore, InstallJobRequest) {
	t.Helper()
	f := newMarketFixture(t)
	st := &deadCtxStore{memStore: f.h.store}
	f.h.m.store = st
	v1 := f.entryFor(t, manifestV("1.0.0", testDigest, "[read]", "[]", extraV1), testDigest)
	f.publish(t, 1, v1)
	if job := runJob(t, f, jobReq(v1, "")); job.State != JobReady {
		t.Fatalf("v1 = %+v", job)
	}
	v2 := f.entryFor(t, f.manifest("2.0.0", testDigest2, "[read]"), testDigest2)
	f.publish(t, 2, v2)
	if _, err := f.mk.Refresh(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	return f, st, jobReq(v2, "")
}

func shortLimit(f *marketFixture) {
	f.h.m.cfg.StartTimeout = 10 * time.Millisecond
	f.mk.Jobs().SetLimits(func() JobLimits { return JobLimits{ImagePull: 500 * time.Millisecond} })
}

func TestUpdateIsUndoneAfterItsTimeLimitEnded(t *testing.T) {
	f, st, req := updateFixture(t, "")
	f.h.m.docker = &hookDocker{fakeDocker: f.h.dk, digest: testDigest2, onCreate: slowPull}
	shortLimit(f)
	job := runJob(t, f, req)
	if job.State != JobRolledBack || job.UndoFailed || !strings.Contains(job.Error, "time limit") {
		t.Fatalf("job = %+v", job)
	}
	if rec := f.h.record(); rec.Version != "1.0.0" || rec.State != StateEnabled || !f.h.m.Running("example") {
		t.Fatalf("record %+v running=%v", rec, f.h.m.Running("example"))
	}

	st.restoreErr = errBoom
	job = runJob(t, f, req)
	if job.State != JobFailed || !job.UndoFailed || !strings.Contains(job.Error, "2.0.0 may still be stored") {
		t.Fatalf("a failed restore was reported as %+v", job)
	}
}

func TestFreshInstallIsRemovedAfterItsTimeLimitEnded(t *testing.T) {
	f := newMarketFixture(t)
	f.h.m.store = &deadCtxStore{memStore: f.h.store}
	f.h.m.docker = &hookDocker{fakeDocker: f.h.dk, digest: testDigest, onCreate: slowPull}
	e := f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest)
	f.publish(t, 1, e)
	shortLimit(f)
	job := runJob(t, f, jobReq(e, ""))
	recs, _ := f.h.m.List(context.Background())
	if job.State != JobRolledBack || job.UndoFailed || len(recs) != 0 || len(f.h.store.keys) != 0 {
		t.Fatalf("job %+v, records %+v, keys %+v", job, recs, f.h.store.keys)
	}
}

func TestUndoneUpdateKeepsWhatAPersonChangedMeanwhile(t *testing.T) {
	fromConfig := "outbound_hosts_from_config: [server_url]\n"
	cases := []struct {
		name    string
		extraV1 string
		change  func(r *Record)
		state   string
		check   func(r Record) bool
		running bool
		says    string
	}{
		{"switched off", "", func(r *Record) { r.State = StateDisabled }, JobRolledBack,
			func(r Record) bool { return r.Version == "1.0.0" && r.State == StateDisabled }, false, "switched off"},
		{"marked for removal", "", func(r *Record) { r.State = StateRemoving }, JobFailed,
			func(r Record) bool { return r.Version == "2.0.0" && r.State == StateRemoving }, false, "stays removed"},
		{"settings saved", "", func(r *Record) { r.ConfigJSON = `{"channel":"ops"}` }, JobRolledBack,
			func(r Record) bool { return r.Version == "1.0.0" && r.ConfigJSON == `{"channel":"ops"}` }, true, ""},
		{"settings open a host nobody confirmed", fromConfig, func(r *Record) { r.ConfigJSON = `{"server_url":"https://new.example.com"}` }, JobFailed,
			func(r Record) bool {
				return r.Version == "2.0.0" && strings.Contains(r.ConfigJSON, "new.example.com") && len(r.OutboundHosts) == 0
			}, false, "Your settings were kept"},
		{"approval narrowed", "", func(r *Record) { r.ApprovedAbilities, r.ApprovedAt = []string{}, "later" }, JobRolledBack,
			func(r Record) bool { return r.Version == "1.0.0" && len(r.ApprovedAbilities) == 0 }, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, _, req := updateFixture(t, tc.extraV1)
			f.h.m.docker = &hookDocker{fakeDocker: f.h.dk, digest: testDigest2, onCreate: func(context.Context) error {
				f.h.store.mu.Lock()
				defer f.h.store.mu.Unlock()
				r := f.h.store.plugins["example"]
				tc.change(&r)
				f.h.store.plugins["example"] = r
				return errBoom
			}}
			job := runJob(t, f, req)
			if job.State != tc.state || job.UndoFailed != (tc.state == JobFailed) || !strings.Contains(job.Error, tc.says) {
				t.Fatalf("job = %+v", job)
			}
			if rec := f.h.record(); !tc.check(rec) || f.h.m.Running("example") != tc.running {
				t.Fatalf("record %+v running=%v", rec, f.h.m.Running("example"))
			}
		})
	}
}

func TestUndoneUpdateDoesNotBringARemovedPluginBack(t *testing.T) {
	f, st, req := updateFixture(t, "")
	f.h.m.docker = &hookDocker{fakeDocker: f.h.dk, digest: testDigest2, onCreate: func(ctx context.Context) error {
		return st.DeletePlugin(ctx, "example")
	}}
	job := runJob(t, f, req)
	recs, _ := f.h.m.List(context.Background())
	if job.State != JobFailed || !strings.Contains(job.Error, "stays removed") || len(recs) != 0 || f.h.m.Running("example") || f.h.dk.count() != 0 {
		t.Fatalf("job %+v, records %+v, containers %d", job, recs, f.h.dk.count())
	}
}

func TestUpdateThatCannotBeAuditedIsUndone(t *testing.T) {
	for _, action := range []string{AuditUpgrade, AuditMarketplaceInstall} {
		t.Run(action, func(t *testing.T) {
			f, _, req := updateFixture(t, "")
			f.h.m.audit = failActionAudit{f.h.audit, action}
			job := runJob(t, f, req)
			if rec := f.h.record(); job.State != JobRolledBack || rec.Version != "1.0.0" || !f.h.m.Running("example") {
				t.Fatalf("job %+v, record %+v", job, rec)
			}
		})
	}
}

func TestStartingAJobDoesNotWaitForAnotherDownload(t *testing.T) {
	f, _, req := updateFixture(t, "")
	req.OutboundHosts = []string{}
	type answer struct {
		job InstallJob
		err error
	}
	started := make(chan answer, 1)
	f.mk.mu.Lock()
	go func() {
		job, err := f.mk.Jobs().Start(req, "admin")
		started <- answer{job, err}
	}()
	var got answer
	select {
	case got = <-started:
	case <-time.After(5 * time.Second):
		got.err = errors.New("the start waited for the lock")
	}
	f.mk.mu.Unlock()
	if got.err != nil {
		t.Fatal(got.err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if job, err := f.mk.Jobs().Wait(ctx, got.job.ID); err != nil || job.State != JobReady {
		t.Fatalf("job %+v, err %v", job, err)
	}
}

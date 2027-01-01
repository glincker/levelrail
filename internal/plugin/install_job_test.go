package plugin

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

func jobReq(e Entry, version string) InstallJobRequest {
	return InstallJobRequest{SourceID: BuiltinSourceID, PluginID: e.ID, Version: version, Abilities: []string{"read"}, TrustKeyID: e.PublisherKeyID}
}

func runJob(t *testing.T, f *marketFixture, req InstallJobRequest) InstallJob {
	t.Helper()
	j := f.mk.Jobs()
	st, err := j.Start(req, "admin")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	job, err := j.Wait(ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func stepStates(j InstallJob) string {
	var b strings.Builder
	for _, s := range j.Steps {
		b.WriteString(s.Name + "=" + s.State + " ")
	}
	return strings.TrimSpace(b.String())
}

func TestInstallJobWalksEveryStepAndStartsThePlugin(t *testing.T) {
	f := newMarketFixture(t)
	e := f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest)
	f.publish(t, 1, e)
	job := runJob(t, f, jobReq(e, ""))
	if job.State != JobReady || job.Version != "1.0.0" {
		t.Fatalf("job = %+v", job)
	}
	if got := stepStates(job); got != "downloading=done verifying=done installing=done starting=done" {
		t.Fatalf("steps = %s", got)
	}
	rec, err := f.h.m.Get(context.Background(), "example")
	if err != nil || rec.State != StateEnabled || !f.h.m.Running("example") {
		t.Fatalf("record %+v running=%v err=%v", rec, f.h.m.Running("example"), err)
	}
	acts := strings.Join(f.h.audit.actions(), ",")
	for _, want := range []string{AuditInstallJobStart, AuditInstallJobFinish} {
		if !strings.Contains(acts, want) {
			t.Fatalf("audit %q missing %s", acts, want)
		}
	}
}

func TestInstallJobFailureAtEachStepLeavesNothingBehind(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(f *marketFixture, e Entry) InstallJobRequest
		wantState string
		wantStep  string
	}{
		{"download", func(f *marketFixture, e Entry) InstallJobRequest {
			f.indexErr = ErrSourceNotFound
			return jobReq(e, "")
		}, JobFailed, StepDownload},
		{"verify", func(_ *marketFixture, e Entry) InstallJobRequest { return jobReq(e, "9.9.9") }, JobFailed, StepVerify},
		{"install untrusted key", func(_ *marketFixture, e Entry) InstallJobRequest {
			r := jobReq(e, "")
			r.TrustKeyID = ""
			return r
		}, JobFailed, StepInstall},
		{"start", func(f *marketFixture, e Entry) InstallJobRequest {
			f.h.rpc.describe.Name = "someone-else"
			return jobReq(e, "")
		}, JobRolledBack, StepStart},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newMarketFixture(t)
			e := f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest)
			f.publish(t, 1, e)
			req := tc.setup(f, e)
			job := runJob(t, f, req)
			if job.State != tc.wantState {
				t.Fatalf("state = %s (%s), want %s", job.State, job.Error, tc.wantState)
			}
			for _, s := range job.Steps {
				if (s.Name == tc.wantStep) != (s.State == stepFailed) {
					t.Fatalf("steps = %s, failing step should be %s", stepStates(job), tc.wantStep)
				}
			}
			if recs, _ := f.h.m.List(context.Background()); len(recs) != 0 {
				t.Fatalf("a record was left: %+v", recs)
			}
			if len(f.h.store.keys) != 0 {
				t.Fatalf("a trust key was left: %+v", f.h.store.keys)
			}
			if n := f.h.dk.count(); n != 0 {
				t.Fatalf("%d containers were left", n)
			}
			if _, err := os.Stat(filepath.Join(f.h.m.cfg.DataDir, "plugins", "example", "run", socketFile)); err == nil {
				t.Fatal("the socket file was left")
			}
		})
	}
}

func TestFailedUpgradeKeepsThePreviousVersionRunning(t *testing.T) {
	f := newMarketFixture(t)
	v1 := f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest)
	f.publish(t, 1, v1)
	if job := runJob(t, f, jobReq(v1, "")); job.State != JobReady {
		t.Fatalf("v1 = %+v", job)
	}
	v2 := f.entryFor(t, f.manifest("2.0.0", testDigest2, "[read]"), testDigest2)
	f.publish(t, 2, v2)
	if _, err := f.mk.Refresh(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	dials := 0
	good := f.h.m.dial
	f.h.m.dial = func(ctx context.Context, sock string, uid, gid int) (rpcClient, io.Closer, error) {
		dials++
		if dials == 1 {
			return nil, nil, errors.New("handshake refused by https://user:secret@registry.example.com/x")
		}
		return good(ctx, sock, uid, gid)
	}
	job := runJob(t, f, jobReq(v2, ""))
	if job.State != JobRolledBack {
		t.Fatalf("state = %s (%s)", job.State, job.Error)
	}
	if strings.Contains(job.Error, "secret") || strings.Contains(job.Error, "registry.example.com") {
		t.Fatalf("error leaks a credential URL: %q", job.Error)
	}
	rec, _ := f.h.m.Get(context.Background(), "example")
	if rec.Version != "1.0.0" || rec.State != StateEnabled || rec.Digest != testDigest {
		t.Fatalf("previous version not restored: %+v", rec)
	}
	if !f.h.m.Running("example") {
		t.Fatal("the previous version is not running")
	}
}

func TestInstallJobConcurrencyRules(t *testing.T) {
	f := newMarketFixture(t)
	e := f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest)
	f.publish(t, 1, e)
	gate := make(chan struct{})
	inner := f.mk.fetchFile
	f.mk.fetchFile = func(ctx context.Context, u string, n int64) ([]byte, error) {
		<-gate
		return inner(ctx, u, n)
	}
	j := f.mk.Jobs()
	j.SetLimits(func() JobLimits { return JobLimits{MaxConcurrent: 1} })
	st, err := j.Start(jobReq(e, ""), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := j.Start(jobReq(e, ""), "admin"); !errors.Is(err, ErrInstallInProgress) {
		t.Fatalf("same plugin twice = %v, want ErrInstallInProgress", err)
	}
	other := jobReq(e, "")
	other.PluginID = "another-plugin"
	if _, err := j.Start(other, "admin"); !errors.Is(err, ErrTooManyInstalls) {
		t.Fatalf("over the cap = %v, want ErrTooManyInstalls", err)
	}
	close(gate)
	if _, err := j.Wait(context.Background(), st.ID); err != nil {
		t.Fatal(err)
	}
}

func TestFinishedJobsAreEvictedAfterRetention(t *testing.T) {
	f := newMarketFixture(t)
	e := f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest)
	f.publish(t, 1, e)
	j := f.mk.Jobs()
	clock := f.h.now
	j.now = func() time.Time { return clock }
	j.SetLimits(func() JobLimits { return JobLimits{Retention: 30 * time.Minute} })
	job := runJob(t, f, jobReq(e, ""))
	if _, err := j.Get(job.ID); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(31 * time.Minute)
	if _, err := j.Get(job.ID); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("after retention = %v, want ErrJobNotFound", err)
	}
}

func TestOrphanSweepOnlyTouchesIdsWithoutRecords(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.installApprovedEnabled("[read]", []string{"read"})
	plugins := filepath.Join(h.m.cfg.DataDir, "plugins")
	old := h.now.Add(-48 * time.Hour)
	for _, id := range []string{"ghost", "example", "fresh"} {
		dir := filepath.Join(plugins, id, "run")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if id != "fresh" {
			if err := os.Chtimes(filepath.Join(plugins, id), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	h.dk.containers["ns-plugin-ghost"] = &docker.ContainerState{ID: "c-ghost", Name: "ns-plugin-ghost", Labels: map[string]string{"ns.plugin": "ghost"}}
	if got := h.m.SweepOrphans(ctx, 24*time.Hour); len(got) != 1 || got[0] != "ghost" {
		t.Fatalf("swept %v, want [ghost]", got)
	}
	for id, want := range map[string]bool{"ghost": false, "example": true, "fresh": true} {
		if _, err := os.Stat(filepath.Join(plugins, id)); (err == nil) != want {
			t.Fatalf("%s present=%v, want %v", id, err == nil, want)
		}
	}
	if _, err := h.m.RemoveOrphans(ctx, "example", "admin"); !errors.Is(err, ErrHasRecord) {
		t.Fatalf("installed plugin = %v, want ErrHasRecord", err)
	}
	if _, err := h.m.RemoveOrphans(ctx, "../etc", "admin"); err == nil {
		t.Fatal("a path-shaped id was accepted")
	}
	if !strings.Contains(strings.Join(h.audit.actions(), ","), AuditOrphanRemove) {
		t.Fatal("orphan removal was not audited")
	}
}

func TestJobErrorsNeverCarryCredentialsOrHostPaths(t *testing.T) {
	err := errors.New("fetch https://user:hunter2@host.example/x failed, wrote /var/lib/levelrail/plugins/x/run/s.sock (http://10.0.0.1:8080/a)")
	got := sanitizeJobError(err)
	for _, bad := range []string{"hunter2", "host.example", "/var/lib", "10.0.0.1"} {
		if strings.Contains(got, bad) {
			t.Fatalf("%q still contains %q", got, bad)
		}
	}
	if long := sanitizeJobError(errors.New(strings.Repeat("a", 1000))); len(long) > maxJobError {
		t.Fatalf("length %d", len(long))
	}
}

func TestUnknownPluginsStayWhileHeld(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	dir := filepath.Join(h.m.cfg.DataDir, "plugins", "ghost")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	old := h.now.Add(-48 * time.Hour)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	h.dk.containers["ns-plugin-ghost"] = &docker.ContainerState{ID: "c-ghost", Name: "ns-plugin-ghost", Labels: map[string]string{"ns.plugin": "ghost"}}
	why := "a restore waits"
	h.m.SetOrphanAge(func() time.Duration { return 24 * time.Hour })
	h.m.SetOrphanHold(func() string { return why })
	h.m.sweepOnStart(ctx)
	h.m.removeOrphans(ctx, map[string]bool{})
	if _, err := os.Stat(dir); err != nil || h.dk.containers["ns-plugin-ghost"] == nil {
		t.Fatalf("a plugin the restored database does not know was removed: %v", err)
	}
	why = ""
	h.m.sweepOnStart(ctx)
	if _, err := os.Stat(dir); err == nil || h.dk.containers["ns-plugin-ghost"] != nil {
		t.Fatal("the leftover stayed after the hold ended")
	}
}

func TestInstallJobRefusesAListingChangedAfterTheReview(t *testing.T) {
	f := newMarketFixture(t)
	reviewed := f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest)
	f.publish(t, 1, f.entryFor(t, f.manifest("2.0.0", testDigest2, "[read]"), testDigest2))
	req := jobReq(reviewed, reviewed.Version)
	req.Digest = reviewed.Digest
	job := runJob(t, f, req)
	if job.State != JobFailed || !strings.Contains(job.Error, "changed since you reviewed it") {
		t.Fatalf("job = %+v", job)
	}
	if recs, _ := f.h.m.List(context.Background()); len(recs) != 0 {
		t.Fatalf("a record was left: %+v", recs)
	}
}

func TestInstallJobChecksTheReviewedHosts(t *testing.T) {
	cases := []struct {
		name     string
		reviewed []string
		refused  bool
	}{
		{"absent is not checked", nil, false},
		{"same set in another order and case", []string{"B.example.com", "a.example.com"}, false},
		{"a host that was not reviewed", []string{"a.example.com"}, true},
		{"reviewed none", []string{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newMarketFixture(t)
			e := f.entryFor(t, manifestV("1.0.0", testDigest, "[read]", "[a.example.com, b.example.com]", ""), testDigest)
			f.publish(t, 1, e)
			req := jobReq(e, "")
			req.OutboundHosts = tc.reviewed
			if !tc.refused {
				if job := runJob(t, f, req); job.State != JobReady {
					t.Fatalf("job = %+v", job)
				}
				return
			}
			_, err := f.mk.Jobs().Start(req, "admin")
			if !errors.Is(err, ErrChanged) || !strings.Contains(err.Error(), "b.example.com") {
				t.Fatalf("err = %v", err)
			}
			if recs, _ := f.h.m.List(context.Background()); len(recs) != 0 || len(f.h.store.keys) != 0 {
				t.Fatalf("something changed: records %+v keys %+v", recs, f.h.store.keys)
			}
		})
	}
}

func TestPreviewShowsNewAndDroppedHosts(t *testing.T) {
	f := newMarketFixture(t)
	v1 := f.entryFor(t, manifestV("1.0.0", testDigest, "[read]", "[old.example.com]", ""), testDigest)
	f.publish(t, 1, v1)
	if job := runJob(t, f, jobReq(v1, "")); job.State != JobReady {
		t.Fatalf("v1 = %+v", job)
	}
	f.publish(t, 2, f.entryFor(t, manifestV("2.0.0", testDigest2, "[read]", "[new.example.com]", ""), testDigest2))
	if _, err := f.mk.Refresh(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	pv, err := f.mk.Preview(context.Background(), BuiltinSourceID, "example")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(pv.AddedHosts, ",") != "new.example.com" || strings.Join(pv.RemovedHosts, ",") != "old.example.com" || strings.Join(pv.EffectiveHosts, ",") != "new.example.com" {
		t.Fatalf("preview = %+v", pv)
	}
}

func TestInstallJobPanicFailsAndFreesSlot(t *testing.T) {
	f := newMarketFixture(t)
	e := f.entryFor(t, f.manifest("1.0.0", testDigest, "[read]"), testDigest)
	f.publish(t, 1, e)
	f.mk.fetchFile = func(context.Context, string, int64) ([]byte, error) { panic("boom") }
	for i := 1; i <= 2; i++ {
		if job := runJob(t, f, jobReq(e, "")); job.State != JobFailed {
			t.Fatalf("job %d state = %s, want failed", i, job.State)
		}
	}
}

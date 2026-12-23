package deploy

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type fakeSnapshot struct {
	err      error
	apps     []string
	finished []string
}

func (f *fakeSnapshot) BeforeRelease(_ context.Context, app, _ string) (func(context.Context, string), error) {
	f.apps = append(f.apps, app)
	if f.err != nil {
		return nil, f.err
	}
	return func(_ context.Context, id string) { f.finished = append(f.finished, id) }, nil
}

// A git build and an image deploy share the policy: no snapshot, no new release.
func TestRequiredSnapshotGuardsBuildsAndImages(t *testing.T) {
	buildDeploy := func(h SnapshotHook, st *fakeServiceStore) error {
		p := New(&fakeBuilder{result: &build.Result{Tag: "web:abc"}}, st, WithSnapshot(h))
		_, err := p.Deploy(context.Background(), Request{
			ServiceName: "web", CommitSHA: "abc", ImageRepo: "web", SourceDir: t.TempDir(), AttemptID: "dep_1",
			Service: spec.Service{Port: 80, Build: spec.Build{Type: spec.BuildDockerfile}},
		}, nil)
		return err
	}
	imageDeploy := func(tr ImageTrigger) error {
		_, err := tr.Deploy(context.Background(), store.DesiredService{Name: "web", Image: "web:live"}, "web:new")
		return err
	}
	refuse := func() *fakeSnapshot { return &fakeSnapshot{err: ErrSnapshotRequired} }

	st := &fakeServiceStore{}
	if err := buildDeploy(refuse(), st); !errors.Is(err, ErrSnapshotRequired) || st.saveCalls != 0 {
		t.Fatalf("build: err = %v, saves = %d; want refused with nothing saved", err, st.saveCalls)
	}
	ok := &fakeSnapshot{}
	if err := buildDeploy(ok, st); err != nil || st.saveCalls != 1 || len(ok.finished) != 1 || ok.finished[0] != "dep_1" {
		t.Fatalf("build: err = %v, saves = %d, linked = %v; want saved and linked to dep_1", err, st.saveCalls, ok.finished)
	}

	ist, n := &fakeImageDeployStore{}, &fakeNudger{}
	if err := imageDeploy(ImageTrigger{Store: ist, Nudger: n, Snapshot: refuse()}); !errors.Is(err, ErrSnapshotRequired) || len(ist.saved) != 0 || n.calls != 0 {
		t.Fatalf("image: err = %v, saves = %d, nudges = %d; want refused", err, len(ist.saved), n.calls)
	}
	if len(ist.attempts) != 1 || len(ist.finished) != 1 {
		t.Fatalf("image: attempts = %d, finished = %d; want the refusal in history", len(ist.attempts), len(ist.finished))
	}
	for _, tr := range []ImageTrigger{
		{Rollback: true},
		{Source: store.DeployAttemptSourceAutoRollback},
	} {
		tr.Store, tr.Snapshot = ist, refuse()
		if err := imageDeploy(tr); err != nil {
			t.Fatalf("rollback must not need a snapshot: %v", err)
		}
	}
}

// A caller's word that a deploy is a rollback counts only for content that already succeeded.
func TestClaimedRollbackNeedsProvenContent(t *testing.T) {
	const seen, fresh = "sha256:aaa", "sha256:bbb"
	attempts := []store.DeployAttempt{
		{Status: store.DeployAttemptStatusSucceeded, ImageDigest: seen},
		{Status: store.DeployAttemptStatusFailed, ImageDigest: fresh},
	}
	known := func(_ context.Context, d string) bool { return SucceededDigest(attempts, d) }
	for ref, refused := range map[string]bool{"web:1@" + seen: false, "web:1@" + fresh: true, "web:1": true} {
		st := &fakeImageDeployStore{}
		tr := ImageTrigger{Store: st, Snapshot: &fakeSnapshot{err: ErrSnapshotRequired}, KnownGood: known}
		_, err := tr.Deploy(context.Background(), store.DesiredService{Name: "web", Image: "web:live"}, ref)
		if errors.Is(err, ErrSnapshotRequired) != refused || (len(st.saved) == 0) != refused {
			t.Errorf("%s: err = %v, saves = %d; want refused %v", ref, err, len(st.saved), refused)
		}
	}
}

// flippingLocks answers each lock read from a script, like an operator changing the lock mid-deploy.
type flippingLocks struct {
	fakeLocks
	reads []bool
}

func (f *flippingLocks) GetPublishLock(context.Context, string) (*store.PublishLock, error) {
	locked := f.reads[0]
	if len(f.reads) > 1 {
		f.reads = f.reads[1:]
	}
	if !locked {
		return nil, nil
	}
	return &store.PublishLock{}, nil
}

// A build whose snapshot was skipped because of the lock never goes live when the lock is lifted meanwhile.
func TestLockChangeDuringDeployNeverSkipsSnapshot(t *testing.T) {
	for name, tc := range map[string]struct {
		reads []bool
		snaps int
	}{"lifted": {[]bool{true, false}, 0}, "set": {[]bool{false, true}, 1}} {
		st, snap := &fakeServiceStore{}, &fakeSnapshot{}
		p := New(&fakeBuilder{result: &build.Result{Tag: "web:abc"}}, st, WithSnapshot(snap), WithPublishLocks(&flippingLocks{reads: tc.reads}))
		_, err := p.Deploy(context.Background(), Request{
			ServiceName: "web", CommitSHA: "abc", ImageRepo: "web", SourceDir: t.TempDir(), AttemptID: "dep_1",
			Service: spec.Service{Port: 80, Build: spec.Build{Type: spec.BuildDockerfile}},
		}, nil)
		if err != nil || st.saveCalls != 0 || len(snap.apps) != tc.snaps {
			t.Errorf("%s: err = %v, saves = %d, snapshots = %d; want held with %d", name, err, st.saveCalls, len(snap.apps), tc.snaps)
		}
	}
}

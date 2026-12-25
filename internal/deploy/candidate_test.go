package deploy

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type candidateBuilderFunc func(ctx context.Context, req Request) (string, error)

func (f candidateBuilderFunc) Deploy(ctx context.Context, req Request, _ func(build.ProgressEvent)) (string, error) {
	return f(ctx, req)
}

func TestBuildCandidateStopsBeforeTheAppChanges(t *testing.T) {
	saved := false
	pipeline := func(ctx context.Context, req Request) (string, error) {
		d := store.DesiredService{Image: "web:abc", ImageID: "sha256:1"}
		if err := req.RefreshDesired(ctx, &d); err != nil {
			return "", err
		}
		if err := req.Commit(); err != nil {
			return "", err
		}
		saved = true
		return d.Image, nil
	}
	img, id, err := BuildCandidate(context.Background(), candidateBuilderFunc(pipeline), Request{}, nil)
	if err != nil || img != "web:abc" || id != "sha256:1" || saved {
		t.Fatalf("got %q %q %v saved=%v", img, id, err, saved)
	}
	gate := errors.New("gate refused")
	if _, _, err := BuildCandidate(context.Background(), candidateBuilderFunc(func(context.Context, Request) (string, error) { return "", gate }), Request{}, nil); !errors.Is(err, gate) {
		t.Fatalf("a refused build must fail the candidate, got %v", err)
	}
	if _, _, err := BuildCandidate(context.Background(), candidateBuilderFunc(func(context.Context, Request) (string, error) { return "dir", nil }), Request{}, nil); err == nil {
		t.Fatal("a pipeline that went live must be an error")
	}
}

func TestCandidateServiceSharesNoFilesPortsOrNames(t *testing.T) {
	port := 8080
	app := store.DesiredService{
		Name: "web", Image: "web:old", Domains: []string{"www.example.com"}, Replicas: 3, HostPort: &port,
		PublishedPorts: []store.PublishedPort{{}}, Volumes: []store.ServiceVolume{{}}, BindMounts: []store.ServiceBindMount{{}},
		Hooks: &store.ServiceHooks{}, InternalDNSNames: []string{"web.internal"}, BindAddress: "public", ExecEnabled: true,
		GrantedCaps: []string{"NET_ADMIN"}, Env: map[string]string{"A": "1"}, ProjectID: "p", EnvironmentID: "e",
	}
	got := CandidateService(app, "web--try-1", "try-x.example.com", "web:new", "sha256:2", false, false)
	if got.HostPort != nil || got.PublishedPorts != nil || got.Volumes != nil || got.BindMounts != nil || got.Hooks != nil ||
		got.InternalDNSNames != nil || got.BindAddress != "" || got.ExecEnabled || got.GrantedCaps != nil || got.Replicas != 1 {
		t.Fatalf("copy still shares something with the app: %+v", got)
	}
	if len(got.Domains) != 1 || got.Domains[0] != "try-x.example.com" || got.ImageIDRef != "web:new" || got.ImageID != "sha256:2" {
		t.Fatalf("copy = %+v", got)
	}
	if got.Env["A"] != "1" || got.ProjectID != "p" || got.EnvironmentID != "e" {
		t.Fatal("the copy must keep the app's config and scope")
	}
}

func TestCandidateServiceRunsHelpersOnlyWhenAskedAndDropsOperatorLabels(t *testing.T) {
	app := store.DesiredService{
		Name: "web", InitContainers: []spec.InitContainer{{Name: "migrate"}}, Sidecars: []spec.Sidecar{{Name: "worker"}},
		Labels: map[string]string{"traefik.enable": "true", spec.NoSharedEnvLabel: "true"},
	}
	got := CandidateService(app, "web--try-1", "try-x.example.com", "web:new", "", false, false)
	if len(got.InitContainers) != 0 || len(got.Sidecars) != 0 {
		t.Fatalf("a trial must not run the app's init containers or sidecars by default: %+v", got)
	}
	if len(got.Labels) != 1 || got.Labels[spec.NoSharedEnvLabel] != "true" || len(app.Labels) != 2 {
		t.Fatalf("labels = %v, want only the reserved one, and the app's own untouched", got.Labels)
	}
	if got = CandidateService(app, "web--try-1", "try-x.example.com", "web:new", "", false, true); len(got.InitContainers) != 1 || len(got.Sidecars) != 1 {
		t.Fatalf("the opt-in must keep both: %+v", got)
	}
}

// A trial starts while the app is locked, so the lock must not skip the snapshot the app requires.
func TestLockedCandidateBuildStillNeedsTheSnapshot(t *testing.T) {
	st, snap := &fakeServiceStore{}, &fakeSnapshot{err: ErrSnapshotRequired}
	p := New(&fakeBuilder{result: &build.Result{Tag: "web:abc"}}, st, WithSnapshot(snap), WithPublishLocks(&flippingLocks{reads: []bool{true}}))
	_, _, err := BuildCandidate(context.Background(), p, Request{
		ServiceName: "web", CommitSHA: "abc", ImageRepo: "web", SourceDir: t.TempDir(), AttemptID: "dep_1",
		Service: spec.Service{Port: 80, Build: spec.Build{Type: spec.BuildDockerfile}},
	}, nil)
	if !errors.Is(err, ErrSnapshotRequired) || len(snap.apps) != 1 || st.saveCalls != 0 {
		t.Fatalf("err = %v, snapshots = %d, saves = %d; want refused by the snapshot", err, len(snap.apps), st.saveCalls)
	}
}

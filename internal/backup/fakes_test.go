package backup

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeResticRuntime struct {
	docker.Runtime
	specs   []docker.ContainerSpec
	cmds    [][]string
	reply   func(args []string) (string, error)
	removed int
}

func (f *fakeResticRuntime) Create(_ context.Context, s docker.ContainerSpec) (string, error) {
	f.specs = append(f.specs, s)
	return "c1", nil
}
func (f *fakeResticRuntime) Start(context.Context, string) error { return nil }
func (f *fakeResticRuntime) Remove(context.Context, string, bool) error {
	f.removed++
	return nil
}
func (f *fakeResticRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	f.cmds = append(f.cmds, cmd)
	out, err := f.reply(cmd)
	return io.NopCloser(&thenErr{r: strings.NewReader(out), err: err}), nil
}

type thenErr struct {
	r   io.Reader
	err error
}

func (t *thenErr) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err == io.EOF && t.err != nil {
		return n, t.err
	}
	return n, err
}

type mapSecrets map[string]string

func (m mapSecrets) Resolve(_ context.Context, _, k string) (string, error) {
	v, ok := m[k]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}

const testResticPassword = "pw-very-secret"

func testResticDest() Destination {
	return Destination{TargetID: "t1", Provider: "custom", Endpoint: "http://s3.example:9000", Region: "r", Bucket: "b", AccessKeyID: "AKID", SecretAccessKey: "sk-very-secret"}
}

func testRestic(rt docker.Runtime) *Restic {
	return &Restic{Runtime: rt, Secrets: mapSecrets{ResticPasswordKey: testResticPassword}}
}

func exitErr(code int, stderr string) error {
	return &docker.ExecExitError{ExitCode: code, Stderr: stderr}
}

func protectFixture(t *testing.T) (*store.DB, *VolumeProtector, *bool) {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	on := true
	return db, &VolumeProtector{
		Store:           db,
		Enabled:         func(context.Context) bool { return on },
		PreferredTarget: func(context.Context) string { return "" },
		Schedule:        func(context.Context) string { return "0 3 * * *" },
		Retention:       func(context.Context) RetentionPolicy { return RetentionPolicy{Daily: 7, Weekly: 4, Monthly: 6} },
	}, &on
}

type fakeRepo struct {
	subsets []int
	err     error
}

func (f *fakeRepo) Maintain(_ context.Context, _ Destination, subset, _ int) error {
	f.subsets = append(f.subsets, subset)
	return f.err
}

type fakeChecks struct{ last store.RepositoryCheck }

func (f *fakeChecks) ListIncrementalRepositoryTargets(context.Context) ([]string, error) {
	return []string{"t"}, nil
}

func (f *fakeChecks) GetRepositoryCheck(context.Context, string) (store.RepositoryCheck, error) {
	return f.last, nil
}

func (f *fakeChecks) SaveRepositoryCheck(_ context.Context, c store.RepositoryCheck) error {
	f.last = c
	return nil
}

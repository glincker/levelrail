package deploy

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/spec"
)

type fakeEnvContract struct {
	err error
	n   int
}

func (f *fakeEnvContract) BeforeDeploy(context.Context, string, string, map[string]spec.EnvVar) error {
	f.n++
	return f.err
}

func TestPipeline_EnvContract_BlockStopsBeforeBuild(t *testing.T) {
	builder := &fakeBuilder{result: &build.Result{Tag: "levelrail/web:abc1234"}}
	svcStore := &fakeServiceStore{}
	blocked := errors.New("env contract not met: DATABASE_URL (missing)")
	hook := &fakeEnvContract{err: blocked}
	p := New(builder, svcStore, WithEnvContract(hook))

	_, err := p.Deploy(context.Background(), supplyChainRequest(), nil)
	if !errors.Is(err, blocked) {
		t.Fatalf("err = %v, want the block reason", err)
	}
	if hook.n != 1 || svcStore.saveCalls != 0 || builder.lastReq.Tag != "" {
		t.Fatalf("hook calls=%d saves=%d built=%q, want a stop before the build", hook.n, svcStore.saveCalls, builder.lastReq.Tag)
	}
}

func TestPipeline_EnvContract_PassProceeds(t *testing.T) {
	builder := &fakeBuilder{result: &build.Result{Tag: "levelrail/web:abc1234"}}
	hook := &fakeEnvContract{}
	p := New(builder, &fakeServiceStore{}, WithEnvContract(hook))
	if _, err := p.Deploy(context.Background(), supplyChainRequest(), nil); err != nil {
		t.Fatal(err)
	}
	if hook.n != 1 {
		t.Fatalf("hook calls = %d", hook.n)
	}
}

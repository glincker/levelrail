package deploy

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/spec"
)

type fakeSupplyChain struct {
	err   error
	calls int
	app   string
	id    string
	att   build.Attestations
}

func (f *fakeSupplyChain) AfterBuild(_ context.Context, app, attemptID string, att build.Attestations) error {
	f.calls++
	f.app, f.id, f.att = app, attemptID, att
	return f.err
}

func supplyChainRequest() Request {
	return Request{ServiceName: "web", Service: dockerfileService(), SourceDir: "/repo", CommitSHA: "abc1234", ImageRepo: "levelrail/web", AttemptID: "da_1"}
}

func TestPipeline_SupplyChain_PassesAttestationsToTheHook(t *testing.T) {
	builder := &fakeBuilder{result: &build.Result{Tag: "levelrail/web:abc1234", Attestations: build.Attestations{SBOM: []byte(`{"spdxVersion":"x"}`)}}}
	svcStore := &fakeServiceStore{}
	hook := &fakeSupplyChain{}
	p := New(builder, svcStore, WithSupplyChain(hook), WithBuildAttest(true))

	if _, err := p.Deploy(context.Background(), supplyChainRequest(), nil); err != nil {
		t.Fatal(err)
	}
	if hook.calls != 1 || hook.app != "web" || hook.id != "da_1" || len(hook.att.SBOM) == 0 {
		t.Errorf("hook = %+v", hook)
	}
	if !builder.lastReq.Attest {
		t.Error("WithBuildAttest(true) must set Request.Attest")
	}
	if svcStore.saveCalls != 1 {
		t.Errorf("an allowing hook must let desired state save, got %d saves", svcStore.saveCalls)
	}
}

func TestPipeline_SupplyChain_BlockKeepsThePreviousReleaseServing(t *testing.T) {
	builder := &fakeBuilder{result: &build.Result{Tag: "levelrail/web:abc1234"}}
	svcStore := &fakeServiceStore{}
	blocked := errors.New("supply chain gate blocked this release: 2 critical vulnerabilities")
	p := New(builder, svcStore, WithSupplyChain(&fakeSupplyChain{err: blocked}))

	_, err := p.Deploy(context.Background(), supplyChainRequest(), nil)
	if !errors.Is(err, blocked) {
		t.Fatalf("err = %v, want the block reason", err)
	}
	if !strings.Contains(err.Error(), `service "web"`) {
		t.Errorf("error should name the service: %v", err)
	}
	if svcStore.saveCalls != 0 {
		t.Fatalf("desired state must not change when the gate blocks, got %d saves", svcStore.saveCalls)
	}
}

func TestPipeline_SupplyChain_DefaultsOff(t *testing.T) {
	builder := &fakeBuilder{result: &build.Result{Tag: "levelrail/web:abc1234"}}
	p := New(builder, &fakeServiceStore{})
	if _, err := p.Deploy(context.Background(), supplyChainRequest(), nil); err != nil {
		t.Fatal(err)
	}
	if builder.lastReq.Attest {
		t.Error("attestations are opt in")
	}
}

type fakePartsSupplyChain struct {
	fakeSupplyChain
	partsErr error
}

func (f *fakePartsSupplyChain) AfterUnscannedParts(context.Context, string) error { return f.partsErr }

func TestPipeline_SupplyChain_MultiPlatformWithoutSBOMIsNotAPass(t *testing.T) {
	refused := errors.New("refused")
	for name, tc := range map[string]struct {
		hook   SupplyChainHook
		attest bool
		pinned string
		want   error
	}{
		"gate refuses":            {hook: &fakePartsSupplyChain{partsErr: refused}, attest: true, want: refused},
		"gate allows":             {hook: &fakePartsSupplyChain{}, attest: true},
		"hook cannot judge parts": {hook: &fakeSupplyChain{}, attest: true, want: errPartsNotScanned},
		"attestation off":         {hook: &fakePartsSupplyChain{partsErr: refused}},
		"pinned to one type":      {hook: &fakePartsSupplyChain{partsErr: refused}, attest: true, pinned: "linux/amd64"},
	} {
		t.Run(name, func(t *testing.T) {
			svcStore := &fakeServiceStore{}
			p := New(&fakeBuilder{result: &build.Result{Tag: "levelrail/web:abc1234"}}, svcStore, WithSupplyChain(tc.hook), WithBuildAttest(tc.attest))
			req := supplyChainRequest()
			req.Platforms = build.MultiPlatforms()
			if tc.pinned != "" {
				req.Service.Runtime = &spec.RuntimeOptions{Platform: tc.pinned}
			}
			if _, err := p.Deploy(context.Background(), req, nil); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if saved := svcStore.saveCalls == 1; saved != (tc.want == nil) {
				t.Fatalf("saves = %d", svcStore.saveCalls)
			}
		})
	}
}

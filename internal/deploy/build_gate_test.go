package deploy

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/store"
)

type gateRecorder struct {
	fakeAttemptRecorder
	blocked map[string]bool
}

func (g *gateRecorder) SetDeployAttemptGateBlocked(_ context.Context, id string, blocked bool) error {
	g.blocked[id] = blocked
	return nil
}

type secretScanFunc func() error

func (f secretScanFunc) BeforeDeploy(context.Context, string, string, string, map[string]string) error {
	return f()
}

func TestPipeline_GateRefusalIsRecordedOnTheAttempt(t *testing.T) {
	refused := errors.New("refused")
	for name, tc := range map[string]struct {
		opt     Option
		saveErr error
		want    bool
	}{
		"build gate":   {opt: WithBuildGate(refusingGate{refused}), want: true},
		"supply chain": {opt: WithSupplyChain(&fakeSupplyChain{err: refused}), want: true},
		"secret scan":  {opt: WithSecretScan(secretScanFunc(func() error { return refused })), want: true},
		"image guard":  {opt: WithSupplyChain(nil), saveErr: fmt.Errorf("%w: tier", store.ErrDesiredImageRefused), want: true},
		"all pass":     {opt: WithSupplyChain(&fakeSupplyChain{})},
		"other error":  {opt: WithSupplyChain(&fakeSupplyChain{}), saveErr: refused},
	} {
		t.Run(name, func(t *testing.T) {
			rec := &gateRecorder{blocked: map[string]bool{}}
			b := &fakeBuilder{result: &build.Result{Tag: "levelrail/web:abc1234"}}
			p := New(b, &fakeServiceStore{saveErr: tc.saveErr}, WithAttemptRecorder(rec), tc.opt)
			_, err := p.Deploy(context.Background(), supplyChainRequest(), nil)
			if (err != nil) != (tc.want || tc.saveErr != nil) || rec.blocked["da_1"] != tc.want {
				t.Errorf("recorded %v, err %v, want %v", rec.blocked, err, tc.want)
			}
		})
	}
}

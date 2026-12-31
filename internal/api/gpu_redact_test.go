package api

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/models"
)

func TestGPUPlanner_RedactHolders(t *testing.T) {
	tenant := context.WithValue(context.Background(), teamScopeKey{}, &teamScope{})
	root := context.WithValue(context.Background(), teamScopeKey{}, (*teamScope)(nil))
	own := func(h portHolder) bool { return h.Holder == "mine" }
	all := func(portHolder) bool { return true }
	for name, tc := range map[string]struct {
		ctx     context.Context
		visible func(portHolder) bool
		want    []string
		hidden  []string
	}{
		"tenant":    {tenant, own, []string{"app:mine", "another app"}, []string{"theirs", "llm"}},
		"no filter": {tenant, nil, []string{"another app"}, []string{"mine", "theirs", "llm"}},
		"root":      {root, all, []string{"app:mine", "app:theirs", "model:llm"}, []string{"another app"}},
		"ungated":   {context.Background(), nil, []string{"another app"}, []string{"mine", "theirs", "llm"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := &gpuPlanner{
				nodes: map[string]models.GPUNode{"": {Info: gpuInfoN(3, true)}},
				claims: map[string][]gpu.Claim{"": {
					{Name: "app:mine", Count: 1}, {Name: "app:theirs", Count: 1}, {Name: "model:llm", Count: 1},
				}},
			}
			p.redactHolders(tc.ctx, tc.visible)
			err := p.fit("", gpu.Claim{Name: "app:new"})
			if err == nil {
				t.Fatal("want a refusal")
			}
			for _, s := range tc.want {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("%q lacks %q", err, s)
				}
			}
			for _, s := range tc.hidden {
				if strings.Contains(err.Error(), s) {
					t.Errorf("%q names %q", err, s)
				}
			}
		})
	}
}

package ingress

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

func TestAddLoginGates_FailsClosed(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	noEnv := func(string) string { return "" }
	login := loginGatedHosts(
		map[string]store.AppLoginGate{"web": {App: "web", Enabled: true}},
		[]store.DesiredService{{Name: "web", Domains: []string{"a.test"}}},
		nil,
		map[string]string{"a.test": "web", "fallback.test": "web", "free.test": "other"},
	)
	for name, tc := range map[string]struct {
		builtin builtinGate
		routed  bool
	}{
		"endpoint":    {builtinGate{dial: "127.0.0.1:8080", secret: "s"}, true},
		"no endpoint": {builtinGate{}, false},
	} {
		gates := map[string]*ingress.AuthGate{}
		addLoginGates(context.Background(), logger, gates, login, noEnv, tc.builtin)
		g, gated := gates["a.test"]
		if !gated || (g != nil) != tc.routed {
			t.Errorf("%s: a.test gate = %v present %v", name, g, gated)
		}
		if g, gated := gates["fallback.test"]; !gated || g != nil {
			t.Errorf("%s: fallback host must stay unrouted", name)
		}
		if _, gated := gates["free.test"]; gated {
			t.Errorf("%s: ungated app was gated", name)
		}
	}
}

package squeeze

import (
	"testing"
	"time"
)

func TestLimitPolicy(t *testing.T) {
	env := map[string]string{EnvMarginPercent: "50", EnvMinData: "2h", EnvOOMWindow: "bad"}
	p := LimitPolicyFromEnv(func(k string) string { return env[k] })
	if p.MarginPercent != 50 || p.MinData != 2*time.Hour || p.OOMWindow != DefaultOOMWindow {
		t.Fatalf("policy = %+v", p)
	}
	if got := p.Limit(100<<20, 6<<20); got != 150<<20 {
		t.Errorf("limit = %d, want %d", got, 150<<20)
	}
	if got := p.Limit(1<<20+1, 0); got != 2<<20 {
		t.Errorf("rounded limit = %d, want %d", got, 2<<20)
	}
	if got := p.Limit(1, 6<<20); got != 6<<20 {
		t.Errorf("floored limit = %d, want the floor", got)
	}
}

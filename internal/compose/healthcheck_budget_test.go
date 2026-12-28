package compose

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/spec"
)

func TestStartPeriodBudgetUsesDockerDefaults(t *testing.T) {
	hc := &Healthcheck{Test: healthcheckTest{"CMD", "true"}, StartPeriod: "10s"}
	got, _, err := resolveHealthcheck("web", hc)
	if err != nil || got == nil {
		t.Fatalf("resolveHealthcheck() = %v, %v", got, err)
	}
	// 10s start_period, then Docker's 3 retries at 30s.
	if got.ReadyTimeout != 100*time.Second {
		t.Errorf("ReadyTimeout = %s, want 100s", got.ReadyTimeout)
	}
	h := got.toStoreHealth()
	if h.Startup == nil || h.Startup.Failures != 4 {
		t.Fatalf("Startup = %+v, want 1 start window plus 3 retries", h.Startup)
	}
	if back := exportStartPeriod(h, *h.Readiness); back != 30*time.Second {
		t.Errorf("exported start_period = %s, want one 30s window", back)
	}

	pp := &spec.PlatformProbe{Kind: spec.PlatformProbeTCP, StartPeriod: "10s"}
	platform, err := resolvePlatformProbe("web", pp, 80)
	if err != nil {
		t.Fatal(err)
	}
	if platform.ReadyTimeout != 100*time.Second {
		t.Errorf("platform ReadyTimeout = %s, want 100s", platform.ReadyTimeout)
	}
	ph := platform.toStoreHealth()
	if back := exportStartPeriod(ph, *ph.Readiness); back != 10*time.Second {
		t.Errorf("platform exported start_period = %s, want 10s", back)
	}
}

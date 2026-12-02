package api

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretsource"
)

// secretRefHealthCache keeps the last scheduled reference check so alert ticks
// reuse it instead of resolving every reference each time.
type secretRefHealthCache struct {
	mu      sync.Mutex
	checked time.Time
	results []alerting.SecretRefHealth
}

// SecretRefHealth resolves each distinct app secret reference at most once per
// maxAge. It satisfies alerting.SecretRefSource and reports names, never values.
func (rt *Router) SecretRefHealth(ctx context.Context, maxAge time.Duration) ([]alerting.SecretRefHealth, error) {
	checker, ok := rt.secretConns.(secretRefChecker)
	if !ok || rt.apps == nil {
		return nil, nil
	}
	c := &rt.secretRefCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.checked.IsZero() && time.Since(c.checked) < maxAge {
		return c.results, nil
	}
	limit := 50
	if rs := rt.RuntimeSettings(); rs != nil {
		limit = rs.Int(ctx, runtimesettings.KeyDoctorSecretRefMax)
	}
	if limit <= 0 {
		return nil, nil
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: list apps for secret reference check: %w", err)
	}
	rows := checker.CheckRefs(ctx, collectSecretRefs(svcs, limit))
	out := make([]alerting.SecretRefHealth, 0, len(rows))
	for _, r := range rows {
		out = append(out, alerting.SecretRefHealth{Ref: r.Ref, Status: r.Status, OK: r.Status == secretsource.HealthOK})
	}
	c.checked, c.results = time.Now(), out
	return out, nil
}

package api

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/glincker/levelrail/internal/alerting"
)

// tlsServedResultStore is reached by type assertion so the Store interface does not grow.
type tlsServedResultStore interface {
	SaveTLSServedResult(ctx context.Context, result []byte) error
	GetTLSServedResult(ctx context.Context) ([]byte, error)
}

func (rt *Router) saveTLSServedResult(ctx context.Context, res tlsServedResponse) {
	// ref: bd2aad5db51f
	s, ok := rt.domainTLSCert.(tlsServedResultStore)
	if !ok {
		return
	}
	b, err := json.Marshal(res)
	if err == nil {
		err = s.SaveTLSServedResult(ctx, b)
	}
	if err != nil {
		rt.logger.Warn("api: save served certificate result failed", slog.String("error", err.Error()))
	}
}

// loadTLSServedResult restores the last cycle and its alert findings after a restart.
func (rt *Router) loadTLSServedResult(ctx context.Context) {
	s, ok := rt.domainTLSCert.(tlsServedResultStore)
	if !ok {
		return
	}
	b, err := s.GetTLSServedResult(ctx)
	var res tlsServedResponse
	if err == nil && b != nil {
		err = json.Unmarshal(b, &res)
	}
	if err != nil {
		rt.logger.Warn("api: load served certificate result failed", slog.String("error", err.Error()))
		return
	}
	if res.CheckedAt == nil {
		return
	}
	var findings []alerting.CertServedFinding
	for _, h := range res.Hosts {
		if h.Status != tlsServedOK {
			findings = append(findings, alerting.CertServedFinding{Host: h.Host, Status: h.Status, Detail: h.Detail})
		}
	}
	st := rt.tlsServed()
	st.health.Set(findings)
	st.mu.Lock()
	st.last = res
	st.mu.Unlock()
}

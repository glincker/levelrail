package alerting

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// deviceCertSource is what a CertSource also offers when it knows network gear.
type deviceCertSource interface {
	ListNetworkDevices(ctx context.Context) ([]store.NetworkDevice, error)
}

// ListNetworkDevices keeps gear visible through the proxy suppression wrapper.
func (s suppressedCertSource) ListNetworkDevices(ctx context.Context) ([]store.NetworkDevice, error) {
	// ref: 1e24602aa442
	if inner, ok := s.inner.(deviceCertSource); ok {
		return inner.ListNetworkDevices(ctx)
	}
	return nil, nil
}

// deviceCertInfos is best effort, so a failed read never hides the other certificates.
func deviceCertInfos(ctx context.Context, certs CertSource, warningWindow time.Duration, now time.Time, logger *slog.Logger) []CertInfo {
	source, ok := certs.(deviceCertSource)
	if !ok {
		return nil
	}
	devices, err := source.ListNetworkDevices(ctx)
	if err != nil {
		if logger != nil {
			logger.Warn("alerting: list network device certificates failed", slog.String("error", err.Error()))
		}
		return nil
	}
	var out []CertInfo
	for _, d := range devices {
		end, err := time.Parse(time.RFC3339, d.CertExpiresAt)
		if err != nil {
			continue
		}
		out = append(out, CertInfo{
			Domain: d.Name + " (" + d.Address + ")", Issuer: d.CertIssuer, NotAfter: end,
			Status: CertExpiryStatus(end, now, warningWindow), Device: true,
		})
	}
	return out
}

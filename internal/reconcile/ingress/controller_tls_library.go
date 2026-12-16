package ingress

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// TLSLibrarySettings are the live own certificates library switches.
type TLSLibrarySettings struct {
	Enabled      bool
	SkipACME     bool
	OCSPStapling bool
}

// defaultTLSLibrarySettings match the runtime setting defaults.
var defaultTLSLibrarySettings = TLSLibrarySettings{Enabled: true, SkipACME: true}

// tlsLibraryLister is the optional store surface for the library, so ServiceStore does not grow.
type tlsLibraryLister interface {
	ListTLSLibraryCerts(ctx context.Context) ([]store.TLSLibraryCert, error)
}

// WithTLSLibrarySettings supplies the live library switches, read on every pass.
func WithTLSLibrarySettings(fn func(context.Context) TLSLibrarySettings) Option {
	// ref: d008899fd1ae
	return func(c *Controller) { c.tlsLibrarySettings = fn }
}

func (c *Controller) tlsLibrarySettingsNow(ctx context.Context) TLSLibrarySettings {
	if c.tlsLibrarySettings == nil {
		return defaultTLSLibrarySettings
	}
	return c.tlsLibrarySettings(ctx)
}

// tlsLibraryCerts resolves every active, unexpired library certificate fresh each
// pass. One that cannot be resolved is skipped, so its hosts fall back to
// automatic issuance instead of failing the whole config.
func (c *Controller) tlsLibraryCerts(ctx context.Context, s TLSLibrarySettings) []ingress.LibraryCert {
	lister, ok := c.store.(tlsLibraryLister)
	if !ok || !s.Enabled || c.tlsCertSecrets == nil {
		return nil
	}
	rows, err := lister.ListTLSLibraryCerts(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list own certificates failed, library skipped this pass", slog.String("error", err.Error()))
		return nil
	}
	now := time.Now()
	out := make([]ingress.LibraryCert, 0, len(rows))
	for _, r := range rows {
		if r.Status != store.TLSLibraryStatusActive || !r.Active.NotAfter.After(now) {
			continue
		}
		key := store.TLSLibrarySecretsKey(r.ID, r.ActiveVersion)
		certPEM, err := c.tlsCertSecrets.Resolve(ctx, key, store.DomainTLSCertCertificateEnvKey)
		if err == nil {
			var keyPEM string
			if keyPEM, err = c.tlsCertSecrets.Resolve(ctx, key, store.DomainTLSCertPrivateKeyEnvKey); err == nil {
				out = append(out, ingress.LibraryCert{ID: r.ID, Name: r.Name, Version: r.ActiveVersion, SANs: r.Active.SANs,
					NotAfter: r.Active.NotAfter, CertPEM: certPEM, KeyPEM: keyPEM})
				continue
			}
		}
		c.logger.WarnContext(ctx, "ingress: resolve own certificate failed, its hosts use automatic issuance this pass",
			slog.String("cert_id", r.ID), slog.Int("version", r.ActiveVersion), slog.String("error", err.Error()))
	}
	return out
}

// withLibraryServed adds the library hosts no per-app upload claims to overrides.
func (c *Controller) withLibraryServed(overrides []ingress.TLSCertificateOverride) []ingress.TLSCertificateOverride {
	if len(c.libraryServed) == 0 {
		return overrides
	}
	out := slices.Clone(overrides)
	for _, l := range c.libraryServed {
		if !slices.ContainsFunc(overrides, func(o ingress.TLSCertificateOverride) bool { return strings.EqualFold(o.Host, l.Host) }) {
			out = append(out, l)
		}
	}
	return out
}

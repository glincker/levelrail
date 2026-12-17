package ingress

import (
	"context"
	"log/slog"
	"slices"
	"sync"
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
var defaultTLSLibrarySettings = TLSLibrarySettings{Enabled: true, SkipACME: true, OCSPStapling: true}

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

// libraryLastGood is the set the last pass resolved. It lives in PassMemory, so a
// failed read never unloads a certificate that was being served.
type libraryLastGood struct {
	mu    sync.Mutex
	certs []ingress.LibraryCert
}

func (l *libraryLastGood) set(certs []ingress.LibraryCert) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.certs = certs
}

// unexpired returns a copy of the kept certificates still valid at now.
func (l *libraryLastGood) unexpired(now time.Time) []ingress.LibraryCert {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(l.certs), func(c ingress.LibraryCert) bool { return !c.NotAfter.After(now) })
}

// tlsLibraryCerts resolves every active, unexpired library certificate fresh each
// pass. A read or resolve error keeps the last good one; only removal, disabling
// or expiry hands its hosts back to automatic issuance.
func (c *Controller) tlsLibraryCerts(ctx context.Context, s TLSLibrarySettings) []ingress.LibraryCert {
	lister, ok := c.store.(tlsLibraryLister)
	good := &c.pass.library
	if !ok || !s.Enabled || c.tlsCertSecrets == nil {
		good.set(nil)
		return nil
	}
	now := time.Now()
	rows, err := lister.ListTLSLibraryCerts(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list own certificates failed, keeping the last good set", slog.String("error", err.Error()))
		return good.unexpired(now)
	}
	previous := good.unexpired(now)
	out := make([]ingress.LibraryCert, 0, len(rows))
	for _, r := range rows {
		if r.Status != store.TLSLibraryStatusActive || !r.Active.NotAfter.After(now) {
			continue
		}
		key := r.Active.SecretRef
		certPEM, err := c.tlsCertSecrets.Resolve(ctx, key, store.DomainTLSCertCertificateEnvKey)
		if err == nil {
			var keyPEM string
			if keyPEM, err = c.tlsCertSecrets.Resolve(ctx, key, store.DomainTLSCertPrivateKeyEnvKey); err == nil {
				out = append(out, ingress.LibraryCert{ID: r.ID, Name: r.Name, Version: r.ActiveVersion, SANs: r.Active.SANs,
					NotAfter: r.Active.NotAfter, CertPEM: certPEM, KeyPEM: keyPEM})
				continue
			}
		}
		msg := "ingress: resolve own certificate failed, its hosts use automatic issuance this pass"
		// Only the same version is reused: a replaced or rolled back key must never be served again.
		if i := slices.IndexFunc(previous, func(p ingress.LibraryCert) bool { return p.ID == r.ID && p.Version == r.ActiveVersion }); i >= 0 {
			msg = "ingress: resolve own certificate failed, keeping the last good one"
			out = append(out, previous[i])
		}
		c.logger.WarnContext(ctx, msg,
			slog.String("cert_id", r.ID), slog.Int("version", r.ActiveVersion), slog.String("error", err.Error()))
	}
	good.set(out)
	return out
}

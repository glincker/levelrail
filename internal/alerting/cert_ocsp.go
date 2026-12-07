package alerting

import (
	"context"
	"log/slog"
	"path"
	"strings"
	"time"

	"golang.org/x/crypto/ocsp"
)

// certStorageOCSPPrefix is where certmagic keeps OCSP staples, one DER response per certificate.
const certStorageOCSPPrefix = "ocsp"

// OCSP states reported per certificate. no_responder is neutral: the CA publishes none (for example Let's Encrypt since 2025).
const (
	OCSPGood        = "good"
	OCSPRevoked     = "revoked"
	OCSPUnknown     = "unknown"
	OCSPNoStaple    = "no_staple"
	OCSPStale       = "stale"
	OCSPNoResponder = "no_responder"
)

// OCSPInfo is the read-only revocation view of one certificate's stored staple.
type OCSPInfo struct {
	Status     string
	ThisUpdate time.Time
	NextUpdate time.Time
	// FetchedAt is when the staple was last written to storage.
	FetchedAt time.Time
}

// NeedsAttention is true for a revoked certificate or a staple that exists but is past its next update.
func (o OCSPInfo) NeedsAttention() bool { return o.Status == OCSPRevoked || o.Status == OCSPStale }

// ocspSafeKey mirrors certmagic's storage-safe form of a certificate name.
func ocspSafeKey(name string) string {
	// ref: 4002a23e47d6
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "*", "wildcard_")
}

// ListOCSPStatuses reads the stored staples once and returns each certificate's state keyed by Domain. It never fails the caller: storage errors degrade to no_staple.
func ListOCSPStatuses(ctx context.Context, source CertSource, infos []CertInfo, now time.Time, logger *slog.Logger) map[string]OCSPInfo {
	if logger == nil {
		logger = slog.Default()
	}
	out := make(map[string]OCSPInfo, len(infos))
	keys, err := source.ListCertStorageKeys(ctx, certStorageOCSPPrefix, true)
	if err != nil {
		logger.Warn("alerting: list ocsp staples failed", slog.String("error", err.Error()))
		keys = nil
	}
	for _, info := range infos {
		out[info.Domain] = ocspFor(ctx, source, keys, info, now, logger)
	}
	return out
}

func ocspFor(ctx context.Context, source CertSource, keys []string, info CertInfo, now time.Time, logger *slog.Logger) OCSPInfo {
	prefix := ocspSafeKey(info.Domain) + "-"
	var raw []byte
	var fetched time.Time
	for _, key := range keys {
		base := path.Base(key)
		// Only prefix + hash: a longer name like a.com-b.net must not match a.com.
		if rest, ok := strings.CutPrefix(base, prefix); !ok || rest == "" || strings.ContainsAny(rest, ".-") {
			continue
		}
		v, err := source.GetCertStorageValue(ctx, key)
		if err != nil {
			continue
		}
		if raw == nil || v.ModifiedAt.After(fetched) {
			raw, fetched = v.Value, v.ModifiedAt
		}
	}
	if raw == nil {
		if info.HasOCSPResponder {
			return OCSPInfo{Status: OCSPNoStaple}
		}
		return OCSPInfo{Status: OCSPNoResponder}
	}
	// A nil issuer skips signature checks: this is a display of what Caddy already verified before storing.
	resp, err := ocsp.ParseResponse(raw, nil)
	if err != nil {
		logger.Warn("alerting: parse ocsp staple failed", slog.String("domain", info.Domain), slog.String("error", err.Error()))
		return OCSPInfo{Status: OCSPUnknown, FetchedAt: fetched}
	}
	res := OCSPInfo{ThisUpdate: resp.ThisUpdate, NextUpdate: resp.NextUpdate, FetchedAt: fetched}
	switch {
	case resp.Status == ocsp.Revoked:
		res.Status = OCSPRevoked
	case !resp.NextUpdate.IsZero() && !resp.NextUpdate.After(now):
		res.Status = OCSPStale
	case resp.Status == ocsp.Good:
		res.Status = OCSPGood
	default:
		res.Status = OCSPUnknown
	}
	return res
}

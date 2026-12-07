package cpbackup

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/glincker/levelrail/internal/store"
)

// CertInfo describes the ingress certificate store inside a backup: issued certificates and the ACME account.
// It holds counts and sizes only, never key material.
type CertInfo struct {
	Included    bool  `json:"included"`
	Entries     int   `json:"entries"`
	Bytes       int64 `json:"bytes"`
	ACMEAccount bool  `json:"acme_account"`
}

// certSource sizes the live certificate store.
type certSource interface {
	CertStorageStats(ctx context.Context) (store.CertStats, error)
}

// prepareCerts clears stale issuance locks in the snapshot and, when the operator turned the
// certificate store off, drops it. It reports what the finished snapshot carries.
func (s *Service) prepareCerts(ctx context.Context, snapshot string) (*CertInfo, error) {
	// ref: d7943148b577
	cfg, err := s.Store.GetCPDRSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("load settings: %w", err)
	}
	if err := store.PrepareCertSnapshot(ctx, snapshot, cfg.ExcludeCerts); err != nil {
		return nil, err
	}
	if cfg.ExcludeCerts {
		return &CertInfo{}, nil
	}
	st, err := store.CertStorageStatsFile(ctx, snapshot)
	if err != nil {
		s.logger().Warn("certificate store size unknown", slog.String("error", err.Error()))
		return &CertInfo{Included: true}, nil
	}
	return &CertInfo{Included: true, Entries: st.Entries, Bytes: st.Bytes, ACMEAccount: st.ACMEAccount}, nil
}

// liveCerts sizes the running server's certificate store; nil when the source cannot say.
func (s *Service) liveCerts(ctx context.Context, included bool) *CertInfo {
	src, ok := s.DB.(certSource)
	if !ok {
		return nil
	}
	st, err := src.CertStorageStats(ctx)
	if err != nil {
		return nil
	}
	return &CertInfo{Included: included, Entries: st.Entries, Bytes: st.Bytes, ACMEAccount: st.ACMEAccount}
}

// certCheck reports what a restore will put back, read from the restored database itself.
func certCheck(ctx context.Context, restored string) Check {
	st, err := store.CertStorageStatsFile(ctx, restored)
	if err != nil {
		return Check{Name: "certificates", OK: true, Detail: "warning: could not read the certificate store: " + err.Error()}
	}
	if st.Entries == 0 {
		return Check{Name: "certificates", OK: true, Detail: "no certificates or ACME account in the backup, the server will request new ones"}
	}
	acct := "no ACME account"
	if st.ACMEAccount {
		acct = "ACME account included"
	}
	return Check{Name: "certificates", OK: true, Detail: fmt.Sprintf("%d stored entries (%d bytes), %s, HTTPS can resume without re-issuing", st.Entries, st.Bytes, acct)}
}

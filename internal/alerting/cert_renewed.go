package alerting

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// CertRenewedEventType is emitted when a host serves a new certificate for the same names.
const CertRenewedEventType = "cert.renewed"

// Where the new certificate of a CertRenewedEvent came from.
const (
	CertRenewedAutomatic = "automatic"
	CertRenewedLibrary   = "library"
	CertRenewedAppUpload = "app_upload"
)

// The "levelrail/" prefix is internal: backup stats and certmagic never read it.
const certRenewedStatePrefix = "levelrail/renewal_seen/"

// CertRenewedEvent describes one certificate change. It holds public data only.
type CertRenewedEvent struct {
	Host           string
	Source         string
	OldFingerprint string
	Fingerprint    string
	NotAfter       time.Time
	Issuer         string
	ChainPEM       string
}

// CertRenewalStore reads certificates and remembers the last one seen per host.
type CertRenewalStore interface {
	CertSource
	SaveCertStorageValue(ctx context.Context, key string, value []byte) error
	DeleteCertStorageValue(ctx context.Context, key string) error
}

// CertRenewalWatcher compares each host's certificate with the last one seen.
type CertRenewalWatcher struct {
	Store CertRenewalStore
	// AppUpload reports whether host's uploaded certificate is a per-app upload rather than a library one.
	AppUpload func(ctx context.Context, host string) (bool, error)
	Logger    *slog.Logger
	// IncludeInternal reports internal and self-signed rotations too; nil means no.
	IncludeInternal func(ctx context.Context) bool
	// MaxEvents caps one scan, the rest stay unsaved for the next; nil means no cap.
	MaxEvents func(ctx context.Context) int
	// PendingHosts lists hosts whose certificate was removed on purpose to be re-issued, so their state survives the prune.
	PendingHosts func() []string

	mu sync.Mutex
}

type currentCert struct {
	event    CertRenewedEvent
	names    []string
	custom   bool
	internal bool
	// selfMade covers uploads too, unlike internal, which only ranks automatic certificates.
	selfMade bool
	notNew   time.Time
}

type seenCert struct {
	Fingerprint string   `json:"fingerprint"`
	Names       []string `json:"names"`
	Internal    bool     `json:"internal,omitempty"`
}

// publicChain re-encodes only the blocks that parse as certificates, so a key stored beside them never leaves.
func publicChain(data []byte) (string, *x509.Certificate) {
	// ref: 404808e81cae
	var out strings.Builder
	var leaf *x509.Certificate
	for {
		var block *pem.Block
		if block, data = pem.Decode(data); block == nil {
			return out.String(), leaf
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			continue
		}
		if leaf == nil {
			leaf = cert
		}
		out.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
	}
}

func certNames(c *x509.Certificate) []string {
	names := make([]string, 0, len(c.DNSNames)+len(c.IPAddresses))
	for _, n := range c.DNSNames {
		names = append(names, strings.ToLower(n))
	}
	for _, ip := range c.IPAddresses {
		names = append(names, ip.String())
	}
	sort.Strings(names)
	return slices.Compact(names)
}

// preferred picks the served certificate among several stored for one host.
func (c currentCert) preferred(over currentCert) bool {
	if c.custom != over.custom {
		return c.custom
	}
	if c.internal != over.internal {
		return !c.internal
	}
	return c.notNew.After(over.notNew)
}

func (w *CertRenewalWatcher) current(ctx context.Context) (map[string]currentCert, error) {
	keys, err := w.Store.ListCertStorageKeys(ctx, certStorageCertsPrefix, true)
	if err != nil {
		return nil, fmt.Errorf("alerting: list cert storage keys: %w", err)
	}
	out := map[string]currentCert{}
	for _, key := range keys {
		if path.Ext(key) != ".crt" {
			continue
		}
		v, err := w.Store.GetCertStorageValue(ctx, key)
		if err != nil {
			continue
		}
		chain, leaf := publicChain(v.Value)
		if leaf == nil {
			continue
		}
		host := strings.ToLower(storageKeyDomain(key))
		sum := sha256.Sum256(leaf.Raw)
		issuer := leaf.Issuer.CommonName
		if issuer == "" {
			issuer = strings.Join(leaf.Issuer.Organization, " ")
		}
		c := currentCert{
			event: CertRenewedEvent{Host: host, Source: CertRenewedAutomatic, Fingerprint: hex.EncodeToString(sum[:]),
				NotAfter: leaf.NotAfter.UTC(), Issuer: issuer, ChainPEM: chain},
			names:  certNames(leaf),
			custom: strings.HasPrefix(key, CustomCertStoragePrefix+"/"),
			notNew: leaf.NotBefore,
		}
		c.selfMade = isInternalCert(leaf, key)
		c.internal = !c.custom && c.selfMade
		if prev, ok := out[host]; !ok || c.preferred(prev) {
			out[host] = c
		}
	}
	return out, nil
}

func (w *CertRenewalWatcher) source(ctx context.Context, c currentCert) (string, error) {
	if !c.custom {
		return CertRenewedAutomatic, nil
	}
	if w.AppUpload == nil {
		return CertRenewedLibrary, nil
	}
	app, err := w.AppUpload(ctx, c.event.Host)
	if err != nil {
		return "", err
	}
	if app {
		return CertRenewedAppUpload, nil
	}
	return CertRenewedLibrary, nil
}

// Current returns the certificate host has now, ok is false when it has none.
func (w *CertRenewalWatcher) Current(ctx context.Context, host string) (CertRenewedEvent, bool, error) {
	certs, err := w.current(ctx)
	if err != nil {
		return CertRenewedEvent{}, false, err
	}
	c, ok := certs[strings.ToLower(host)]
	if !ok {
		return CertRenewedEvent{}, false, nil
	}
	c.event.Source, err = w.source(ctx, c)
	return c.event, err == nil, err
}

// Scan returns each change once: the new state is saved before the event is handed out.
func (w *CertRenewalWatcher) Scan(ctx context.Context) ([]CertRenewedEvent, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	certs, err := w.current(ctx)
	if err != nil {
		return nil, err
	}
	logger := w.Logger
	if logger == nil {
		logger = slog.Default()
	}
	includeInternal := w.IncludeInternal != nil && w.IncludeInternal(ctx)
	maxEvents := 0
	if w.MaxEvents != nil {
		maxEvents = w.MaxEvents(ctx)
	}
	var out []CertRenewedEvent
	for _, host := range slices.Sorted(maps.Keys(certs)) {
		c := certs[host]
		key := certRenewedStateKey(host)
		var seen seenCert
		v, err := w.Store.GetCertStorageValue(ctx, key)
		switch {
		case errors.Is(err, store.ErrCertStorageKeyNotFound):
		case err != nil:
			logger.Warn("alerting: read certificate renewal state failed", slog.String("host", host), slog.String("error", err.Error()))
			continue
		default:
			// A corrupt row is treated as a first sighting and rewritten.
			_ = json.Unmarshal(v.Value, &seen)
		}
		if seen.Fingerprint == c.event.Fingerprint {
			continue
		}
		// A self-signed fallback replacing a public certificate is an outage, not a renewal.
		if c.internal && seen.Fingerprint != "" && !seen.Internal {
			continue
		}
		renewed := seen.Fingerprint != "" && slices.Equal(seen.Names, c.names) && (includeInternal || !c.selfMade)
		if renewed && maxEvents > 0 && len(out) >= maxEvents {
			continue
		}
		if renewed {
			if c.event.Source, err = w.source(ctx, c); err != nil {
				logger.Warn("alerting: read certificate source failed", slog.String("host", host), slog.String("error", err.Error()))
				continue
			}
		}
		raw, err := json.Marshal(seenCert{Fingerprint: c.event.Fingerprint, Names: c.names, Internal: c.internal})
		if err != nil {
			return out, fmt.Errorf("alerting: encode certificate renewal state: %w", err)
		}
		if err := w.Store.SaveCertStorageValue(ctx, key, raw); err != nil {
			logger.Warn("alerting: save certificate renewal state failed", slog.String("host", host), slog.String("error", err.Error()))
			continue
		}
		if renewed {
			c.event.OldFingerprint = seen.Fingerprint
			out = append(out, c.event)
		}
	}
	w.prune(ctx, logger)
	return out, nil
}

func certRenewedStateKey(host string) string {
	return certRenewedStatePrefix + strings.Replace(host, "*", "wildcard_", 1) + ".json"
}

// prune drops state for hosts with no stored certificate. Keys decide presence, so an unreadable one is kept.
func (w *CertRenewalWatcher) prune(ctx context.Context, logger *slog.Logger) {
	keys, err := w.Store.ListCertStorageKeys(ctx, certStorageCertsPrefix, true)
	if err != nil {
		logger.Warn("alerting: list certificates for renewal state prune failed", slog.String("error", err.Error()))
		return
	}
	present := map[string]bool{}
	for _, key := range keys {
		if path.Ext(key) == ".crt" {
			present[certRenewedStateKey(strings.ToLower(storageKeyDomain(key)))] = true
		}
	}
	if w.PendingHosts != nil {
		for _, h := range w.PendingHosts() {
			present[certRenewedStateKey(strings.ToLower(h))] = true
		}
	}
	states, err := w.Store.ListCertStorageKeys(ctx, strings.TrimSuffix(certRenewedStatePrefix, "/"), true)
	if err != nil {
		logger.Warn("alerting: list certificate renewal state failed", slog.String("error", err.Error()))
		return
	}
	for _, key := range states {
		if present[key] {
			continue
		}
		if err := w.Store.DeleteCertStorageValue(ctx, key); err != nil {
			logger.Warn("alerting: prune certificate renewal state failed", slog.String("key", key), slog.String("error", err.Error()))
		}
	}
}

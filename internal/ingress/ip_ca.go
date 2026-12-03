package ingress

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	// ipCAPrefix starts the id of every address constrained authority.
	ipCAPrefix = "levelrail-ip-"
	// ipConstraintDomain is the only DNS, mail and URI subtree the root permits. It is under a reserved suffix, so no real name can be signed.
	ipConstraintDomain = "ip-hosting.invalid"

	ipStateKey     = "levelrail/ip-hosting/active"
	ipSetKeyPrefix = "levelrail/ip-hosting/roots/"
	ipCALockName   = "levelrail-ip-ca"

	ipRootLifetime  = 10 * 365 * 24 * time.Hour
	ipRootMinLeft   = 30 * 24 * time.Hour
	ipRootCommon    = "Levelrail IP Local Authority Root"
	ipInterCommon   = "Levelrail IP Local Authority Intermediate"
	ipAuthorityName = "Levelrail IP Local Authority"
)

// IPCAStore is the certificate storage surface the IP authority needs. The root
// key is kept there, beside the other certificate authority keys.
type IPCAStore interface {
	GetCertStorageValue(ctx context.Context, key string) (*store.CertStorageValue, error)
	SaveCertStorageValue(ctx context.Context, key string, value []byte) error
	DeleteCertStorageValue(ctx context.Context, key string) error
	AcquireCertStorageLock(ctx context.Context, name string, staleAfter time.Duration) (bool, error)
	ReleaseCertStorageLock(ctx context.Context, name string) error
}

// IPHostingState is what the running server serves on IP addresses.
type IPHostingState struct {
	Mode      string   `json:"mode"`
	CAID      string   `json:"ca_id"`
	PublicIPs []string `json:"public_ips,omitempty"`
	LANIPs    []string `json:"lan_ips,omitempty"`
}

// IsIPCAKey reports a certificate storage issuer key of an IP hosting authority.
func IsIPCAKey(key string) bool { return strings.HasPrefix(key, ipCAPrefix) }

func ipCAConfig() *CA {
	// ref: cefd89bdead2
	noInstallTrust := false
	return &CA{InstallTrust: &noInstallTrust, Name: ipAuthorityName, RootCommonName: ipRootCommon, IntermediateCommonName: ipInterCommon}
}

func ipCAStorageKey(id, file string) string { return "pki/authorities/" + id + "/" + file }

func canonicalIPv4s(ips []string) ([]net.IP, error) {
	var names []string
	for _, s := range ips {
		v4 := net.ParseIP(strings.TrimSpace(s)).To4()
		if v4 == nil {
			return nil, fmt.Errorf("ingress: ip authority: %q is not an IPv4 address", s)
		}
		names = append(names, v4.String())
	}
	if len(names) == 0 {
		return nil, errors.New("ingress: ip authority needs at least one address")
	}
	slices.Sort(names)
	var out []net.IP
	for _, n := range slices.Compact(names) {
		out = append(out, net.ParseIP(n).To4())
	}
	return out, nil
}

// NewIPRootCA creates a root whose name constraints allow only these addresses.
func NewIPRootCA(ips []string, now time.Time) (id string, certPEM, keyPEM []byte, err error) {
	addrs, err := canonicalIPv4s(ips)
	if err != nil {
		return "", nil, nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", nil, nil, fmt.Errorf("ingress: ip authority key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return "", nil, nil, fmt.Errorf("ingress: ip authority serial: %w", err)
	}
	ranges := make([]*net.IPNet, 0, len(addrs))
	for _, ip := range addrs {
		ranges = append(ranges, &net.IPNet{IP: ip, Mask: net.CIDRMask(32, 32)})
	}
	suffix := hex.EncodeToString(serial.Bytes())[:8]
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: ipRootCommon + " " + suffix},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(ipRootLifetime),
		IsCA:         true, BasicConstraintsValid: true, MaxPathLen: 1,
		KeyUsage:    x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},

		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         []string{ipConstraintDomain},
		PermittedEmailAddresses:     []string{ipConstraintDomain},
		PermittedURIDomains:         []string{ipConstraintDomain},
		PermittedIPRanges:           ranges,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", nil, nil, fmt.Errorf("ingress: ip authority certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", nil, nil, fmt.Errorf("ingress: ip authority key encoding: %w", err)
	}
	sum := sha256.Sum256(der)
	return ipCAPrefix + hex.EncodeToString(sum[:6]),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), nil
}

// EnsureIPCA returns the id of the authority constrained to exactly these
// addresses, creating it first if needed. The id changes with the root, so a
// changed address set or a replaced root also changes the ingress config. It
// must succeed before a config names the id, or Caddy would create an
// unconstrained root there.
func EnsureIPCA(ctx context.Context, s IPCAStore, ips []string, now time.Time) (string, error) {
	addrs, err := canonicalIPv4s(ips)
	if err != nil {
		return "", err
	}
	names := make([]string, len(addrs))
	for i, ip := range addrs {
		names[i] = ip.String()
	}
	sum := sha256.Sum256([]byte(strings.Join(names, ",")))
	setKey := ipSetKeyPrefix + hex.EncodeToString(sum[:8])
	if id, ok, err := existingIPCA(ctx, s, setKey, now); err != nil || ok {
		return id, err
	}
	locked, err := s.AcquireCertStorageLock(ctx, ipCALockName, lockStaleAfter)
	if err != nil {
		return "", fmt.Errorf("ingress: ip authority lock: %w", err)
	}
	if !locked {
		return "", errors.New("ingress: another process is creating the ip authority")
	}
	defer func() { _ = s.ReleaseCertStorageLock(ctx, ipCALockName) }()
	if id, ok, err := existingIPCA(ctx, s, setKey, now); err != nil || ok {
		return id, err
	}
	id, certPEM, keyPEM, err := NewIPRootCA(names, now)
	if err != nil {
		return "", err
	}
	// The index goes last, so a partial write is never picked up.
	for _, w := range []struct {
		key   string
		value []byte
	}{{ipCAStorageKey(id, "root.key"), keyPEM}, {ipCAStorageKey(id, "root.crt"), certPEM}, {setKey, []byte(id)}} {
		if err := s.SaveCertStorageValue(ctx, w.key, w.value); err != nil {
			return "", fmt.Errorf("ingress: save ip authority: %w", err)
		}
	}
	return id, nil
}

func existingIPCA(ctx context.Context, s IPCAStore, setKey string, now time.Time) (string, bool, error) {
	v, err := s.GetCertStorageValue(ctx, setKey)
	if errors.Is(err, store.ErrCertStorageKeyNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("ingress: load ip authority: %w", err)
	}
	id := string(v.Value)
	root, err := loadRootCA(ctx, s, id)
	if errors.Is(err, ErrNoInternalRoot) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if _, err := s.GetCertStorageValue(ctx, ipCAStorageKey(id, "root.key")); errors.Is(err, store.ErrCertStorageKeyNotFound) {
		return "", false, nil
	} else if err != nil {
		return "", false, fmt.Errorf("ingress: load ip authority key: %w", err)
	}
	return id, root.NotAfter.Sub(now) > ipRootMinLeft, nil
}

// LoadIPHostingState returns what the server last reported serving, and false
// when ip hosting serves nothing.
func LoadIPHostingState(ctx context.Context, r RootCAReader) (IPHostingState, bool, error) {
	v, err := r.GetCertStorageValue(ctx, ipStateKey)
	if errors.Is(err, store.ErrCertStorageKeyNotFound) {
		return IPHostingState{}, false, nil
	}
	if err != nil {
		return IPHostingState{}, false, fmt.Errorf("ingress: load ip hosting state: %w", err)
	}
	var st IPHostingState
	if err := json.Unmarshal(v.Value, &st); err != nil {
		return IPHostingState{}, false, fmt.Errorf("ingress: parse ip hosting state: %w", err)
	}
	return st, true, nil
}

// SaveIPHostingState records st, writing only when it changed. A nil st removes the record.
func SaveIPHostingState(ctx context.Context, s IPCAStore, st *IPHostingState) error {
	v, err := s.GetCertStorageValue(ctx, ipStateKey)
	found := err == nil
	if err != nil && !errors.Is(err, store.ErrCertStorageKeyNotFound) {
		return fmt.Errorf("ingress: load ip hosting state: %w", err)
	}
	if st == nil {
		if !found {
			return nil
		}
		if err := s.DeleteCertStorageValue(ctx, ipStateKey); err != nil {
			return fmt.Errorf("ingress: remove ip hosting state: %w", err)
		}
		return nil
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("ingress: encode ip hosting state: %w", err)
	}
	if found && string(v.Value) == string(raw) {
		return nil
	}
	if err := s.SaveCertStorageValue(ctx, ipStateKey, raw); err != nil {
		return fmt.Errorf("ingress: save ip hosting state: %w", err)
	}
	return nil
}

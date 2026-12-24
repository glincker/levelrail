// Package gitsshkey holds the SSH deploy key path for private git repos:
// key generation, strict pinned host key checking, and the go-git auth
// method. Nothing here shells out or writes the private key to disk.
package gitsshkey

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"
)

// Pair is a freshly generated deploy key. PrivatePEM must go straight into
// the secrets store and never into a response or log line.
type Pair struct {
	PrivatePEM []byte
	PublicKey  string
}

// Generate makes a new ed25519 deploy key. The public half is in
// authorized_keys format, ready to paste into the repository's deploy keys.
func Generate() (Pair, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Pair{}, fmt.Errorf("gitsshkey: generate key: %w", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "levelrail-deploy-key")
	if err != nil {
		return Pair{}, fmt.Errorf("gitsshkey: marshal private key: %w", err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return Pair{}, fmt.Errorf("gitsshkey: marshal public key: %w", err)
	}
	return Pair{
		PrivatePEM: pem.EncodeToMemory(block),
		PublicKey:  strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " levelrail-deploy-key",
	}, nil
}

// PublicKeyOf derives the shareable public key from a stored private key.
func PublicKeyOf(privatePEM []byte) (string, error) {
	signer, err := ssh.ParsePrivateKey(privatePEM)
	if err != nil {
		return "", errors.New("gitsshkey: stored private key is not readable")
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " levelrail-deploy-key", nil
}

// Fingerprint returns the SHA256 fingerprint of an authorized_keys line.
func Fingerprint(authorizedKey string) (string, error) {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(authorizedKey))
	if err != nil {
		return "", errors.New("gitsshkey: not a valid public key")
	}
	return ssh.FingerprintSHA256(pub), nil
}

// IsSSHURL reports whether go-git would use its ssh transport for repoURL.
// It is deliberately broader than Host's validation so a malformed ssh URL
// still counts as ssh and cannot slip past a fail-closed auth check.
func IsSSHURL(repoURL string) bool {
	ep, err := transport.NewEndpoint(strings.TrimSpace(repoURL))
	return err == nil && ep.Protocol == "ssh"
}

// User returns the login an ssh repo URL names (ssh://user@host/... or
// user@host:path), defaulting to "git" as every major forge expects.
func User(repoURL string) string {
	ep, err := transport.NewEndpoint(strings.TrimSpace(repoURL))
	if err != nil || ep.Protocol != "ssh" || ep.User == "" || strings.ContainsAny(ep.User, " \t\r\n/\\:") {
		return "git"
	}
	return ep.User
}

// Host returns the host:port an SSH repo URL dials, defaulting to port 22.
// It uses go-git's own endpoint parser so the scanner and the cloner always
// agree on the target.
func Host(repoURL string) (string, error) {
	raw := strings.TrimSpace(repoURL)
	ep, err := transport.NewEndpoint(raw)
	if err != nil || ep.Protocol != "ssh" {
		return "", errors.New("gitsshkey: not an ssh url")
	}
	host := ep.Host
	if host == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, " \t\r\n/\\@") {
		return "", errors.New("gitsshkey: invalid ssh host")
	}
	port := ep.Port
	if port == 0 {
		port = 22
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// HostKeyCallback accepts only the pinned key(s). An empty pin is an error,
// never a fallback to accepting anything.
func HostKeyCallback(pinned string) (ssh.HostKeyCallback, error) {
	keys, err := parsePinned(pinned)
	if err != nil {
		return nil, err
	}
	return func(hostname string, _ net.Addr, key ssh.PublicKey) error {
		for _, k := range keys {
			if k.Type() == key.Type() && string(k.Marshal()) == string(key.Marshal()) {
				return nil
			}
		}
		return fmt.Errorf("gitsshkey: host key mismatch for %s (got %s)", hostname, ssh.FingerprintSHA256(key))
	}, nil
}

func parsePinned(pinned string) ([]ssh.PublicKey, error) {
	var keys []ssh.PublicKey
	for _, line := range strings.Split(pinned, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			return nil, errors.New("gitsshkey: pinned host key is not a valid public key")
		}
		keys = append(keys, pub)
	}
	if len(keys) == 0 {
		return nil, errors.New("gitsshkey: no pinned host key")
	}
	return keys, nil
}

// HostKeyAlgorithms lists only the algorithms of the pinned key types, so a
// server holding several host keys presents the pinned one in the handshake.
func HostKeyAlgorithms(pinned string) ([]string, error) {
	keys, err := parsePinned(pinned)
	if err != nil {
		return nil, err
	}
	var algos []string
	for _, k := range keys {
		for _, a := range algorithmsForKeyType(k.Type()) {
			if !slices.Contains(algos, a) {
				algos = append(algos, a)
			}
		}
	}
	return algos, nil
}

// algorithmsForKeyType maps a key type to its signature algorithms. RSA keys
// sign with SHA-2 only; the SHA-1 ssh-rsa algorithm is never offered.
func algorithmsForKeyType(keyType string) []string {
	switch keyType {
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	case ssh.CertAlgoRSAv01:
		return []string{ssh.CertAlgoRSASHA512v01, ssh.CertAlgoRSASHA256v01}
	default:
		return []string{keyType}
	}
}

// AuthMethod builds the go-git auth for a clone: the deploy key held in
// memory plus the pinned host key check. User is "git" for every major forge.
func AuthMethod(privatePEM []byte, pinnedHostKey string) (transport.AuthMethod, error) {
	signer, err := ssh.ParsePrivateKey(privatePEM)
	if err != nil {
		return nil, errors.New("gitsshkey: stored private key is not readable")
	}
	cb, err := HostKeyCallback(pinnedHostKey)
	if err != nil {
		return nil, err
	}
	algos, err := HostKeyAlgorithms(pinnedHostKey)
	if err != nil {
		return nil, err
	}
	return &gitssh.PublicKeys{
		User:   "git",
		Signer: signer,
		HostKeyCallbackHelper: gitssh.HostKeyCallbackHelper{
			HostKeyCallback:   cb,
			HostKeyAlgorithms: algos,
		},
	}, nil
}

// Secret field names of an app's stored deploy key and pinned host key.
const (
	PrivateKeyField = "ssh_private_key"
	HostKeyField    = "ssh_host_key"
)

// SecretReader is the slice of the secrets store a deploy key lookup needs.
type SecretReader interface {
	Exists(ctx context.Context, key, field string) (bool, error)
	Resolve(ctx context.Context, key, field string) (string, error)
}

// DeployKeyAuth loads the deploy key stored under secretsKey. No stored key
// is ErrAuthRequired; a stored but unreadable key is an error without detail.
func DeployKeyAuth(ctx context.Context, s SecretReader, secretsKey string) (transport.AuthMethod, error) {
	if s == nil {
		return nil, ErrAuthRequired
	}
	if ok, err := s.Exists(ctx, secretsKey, PrivateKeyField); err != nil || !ok {
		return nil, ErrAuthRequired
	}
	priv, err := s.Resolve(ctx, secretsKey, PrivateKeyField)
	if err != nil {
		return nil, errDeployKeyUnusable
	}
	host, err := s.Resolve(ctx, secretsKey, HostKeyField)
	if err != nil {
		return nil, errDeployKeyUnusable
	}
	auth, err := AuthMethod([]byte(priv), host)
	if err != nil {
		return nil, errDeployKeyUnusable
	}
	return auth, nil
}

var errDeployKeyUnusable = errors.New("gitsshkey: ssh deploy key or pinned host key is missing or unreadable; set the key again")

var errCaptured = errors.New("gitsshkey: host key captured")

// ErrBlockedScanTarget marks a host key scan refused because the resolved
// address is internal and not on the operator allowlist.
var ErrBlockedScanTarget = errors.New("gitsshkey: scan target is an internal address")

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// checkScanAddr refuses loopback, link-local (including cloud metadata),
// private, CGNAT, multicast and unspecified addresses unless allow lists a
// CIDR or IP covering it. Metadata, multicast and unspecified are never allowable,
// nor is any address never reports; a nil never leaves only the checks here.
func checkScanAddr(addr netip.Addr, allow []string, never func(netip.Addr) bool) error {
	addr = addr.Unmap()
	if never != nil && never(addr) {
		return fmt.Errorf("%w: %s is a link-local or metadata address", ErrBlockedScanTarget, addr)
	}
	if !addr.IsValid() || addr.IsUnspecified() || addr.IsMulticast() || addr.IsLinkLocalMulticast() {
		return fmt.Errorf("%w: %s", ErrBlockedScanTarget, addr)
	}
	if addr.IsLinkLocalUnicast() {
		return fmt.Errorf("%w: %s is a link-local or metadata address", ErrBlockedScanTarget, addr)
	}
	if !addr.IsLoopback() && !addr.IsPrivate() && !cgnat.Contains(addr) {
		return nil
	}
	for _, entry := range allow {
		entry = strings.TrimSpace(entry)
		if p, err := netip.ParsePrefix(entry); err == nil && p.Contains(addr) {
			return nil
		}
		if ip, err := netip.ParseAddr(entry); err == nil && ip.Unmap() == addr {
			return nil
		}
	}
	return fmt.Errorf("%w: %s (list it in the git.ssh_scan_allow_internal setting to permit)", ErrBlockedScanTarget, addr)
}

// scanControl runs after DNS resolution on every dial, so a name that
// resolves or rebinds to an internal address is refused too.
func scanControl(allow []string, never func(netip.Addr) bool) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return err
		}
		return checkScanAddr(ip, allow, never)
	}
}

// ScanHostKey fetches the server's host key for an explicit trust on first
// use. The caller records the returned key and shows its fingerprint. allow
// lists internal CIDRs or IPs the operator permits scanning; never reports
// addresses no allow entry unlocks.
func ScanHostKey(ctx context.Context, hostPort string, timeout time.Duration, allow []string, never func(netip.Addr) bool) (string, error) {
	d := net.Dialer{Timeout: timeout, Control: scanControl(allow, never)}
	conn, err := d.DialContext(ctx, "tcp", hostPort)
	if err != nil {
		return "", fmt.Errorf("gitsshkey: dial %s: %w", hostPort, err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	var got ssh.PublicKey
	cfg := &ssh.ClientConfig{
		User: "git",
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			got = key
			return errCaptured
		},
	}
	_, _, _, err = ssh.NewClientConn(conn, hostPort, cfg)
	if got == nil {
		return "", fmt.Errorf("gitsshkey: read host key from %s: %w", hostPort, err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(got))), nil
}

// maxPublicKeyLen bounds a pasted public key line before it is parsed.
const maxPublicKeyLen = 16 << 10

// ParsePublic validates one authorized_keys public key and returns its
// normalized "type base64" form (comment dropped), key type and SHA256
// fingerprint. Private keys, key options, DSA keys and multi-line input are refused.
func ParsePublic(line string) (normalized, keyType, fingerprint string, err error) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", "", "", errors.New("public key is required")
	}
	if strings.Contains(line, "PRIVATE KEY") {
		return "", "", "", errors.New("that is a private key; paste the public key instead")
	}
	if len(line) > maxPublicKeyLen || strings.ContainsAny(line, "\r\n") {
		return "", "", "", errors.New("public key must be a single authorized_keys line")
	}
	pub, _, options, _, perr := ssh.ParseAuthorizedKey([]byte(line))
	if perr != nil {
		return "", "", "", errors.New("not a valid public key in authorized_keys format")
	}
	if len(options) > 0 {
		return "", "", "", errors.New("key options are not allowed")
	}
	if pub.Type() == "ssh-dss" { // literal: ssh.KeyAlgoDSA is deprecated
		return "", "", "", errors.New("DSA keys are not supported")
	}
	normalized = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	return normalized, pub.Type(), ssh.FingerprintSHA256(pub), nil
}

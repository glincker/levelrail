// Package deviceconfig exports, versions and compares router and switch configurations.
package deviceconfig

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"syscall"

	"golang.org/x/crypto/ssh"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

// Supported device kinds.
const (
	KindOPNsense = "opnsense"
	KindMikroTik = "mikrotik"
	KindOpenWrt  = "openwrt"
)

// Kinds lists the supported device kinds.
var Kinds = []string{KindOPNsense, KindMikroTik, KindOpenWrt}

var errTooLarge = errors.New("deviceconfig: the exported configuration is larger than the configured limit")

// dialControl allows LAN addresses but never metadata or link-local ones.
func dialControl(_, address string, _ syscall.RawConn) error {
	// ref: 66a5435d76a7
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("deviceconfig: dial address: %w", err)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("deviceconfig: dial address: %w", err)
	}
	ip = ip.Unmap().WithZone("")
	if ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return fmt.Errorf("deviceconfig: address %s is not allowed", ip)
	}
	return nil
}

func dialer() *net.Dialer { return &net.Dialer{Control: dialControl} }

func certFingerprint(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "SHA256:" + hex.EncodeToString(sum[:])
}

// httpClient verifies the certificate normally, or against the pinned fingerprint of a self-signed device.
func httpClient(pin string) *http.Client {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if pin != "" {
		cfg.InsecureSkipVerify = true //nolint:gosec // VerifyConnection below pins the leaf instead
		// VerifyConnection also runs on resumed sessions, VerifyPeerCertificate does not.
		cfg.VerifyConnection = func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 || !strings.EqualFold(certFingerprint(cs.PeerCertificates[0].Raw), pin) {
				return errors.New("deviceconfig: the device certificate does not match the pinned fingerprint")
			}
			return nil
		}
	}
	return &http.Client{
		Transport:     &http.Transport{DialContext: dialer().DialContext, TLSClientConfig: cfg, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func fetchHTTP(ctx context.Context, s store.DeviceConfigSource, secret string, maxBytes int64) ([]byte, error) {
	method, path, body := http.MethodGet, "/api/core/backup/download/this", []byte(nil)
	if s.Kind == KindMikroTik {
		method, path, body = http.MethodPost, "/rest/execute", []byte(`{"script":"/export","as-string":""}`)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+s.Address+path, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("deviceconfig: invalid device address")
	}
	req.SetBasicAuth(s.Username, secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpClient(s.Fingerprint).Do(req)
	if err != nil {
		var unknown x509.UnknownAuthorityError
		if errors.As(err, &unknown) && unknown.Cert != nil {
			return nil, fmt.Errorf("deviceconfig: self-signed certificate, pin it as the fingerprint after checking it: %s", certFingerprint(unknown.Cert.Raw))
		}
		return nil, fmt.Errorf("deviceconfig: request failed: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("deviceconfig: the device answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	data, err := readCapped(resp.Body, maxBytes)
	if err != nil || s.Kind != KindMikroTik {
		return data, err
	}
	var out struct {
		Ret string `json:"ret"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.Ret == "" {
		return nil, errors.New("deviceconfig: unexpected answer from the RouterOS REST API (needs version 7)")
	}
	return []byte(out.Ret), nil
}

func readCapped(r io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("deviceconfig: read: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, errTooLarge
	}
	return data, nil
}

// fetchSSH runs `uci export` on OpenWrt. secret is a password or a PEM private key.
func fetchSSH(ctx context.Context, s store.DeviceConfigSource, secret string, maxBytes int64) ([]byte, error) {
	algo, fp, err := backup.ParseSFTPHostKey(s.Fingerprint)
	if err != nil {
		return nil, errors.New("deviceconfig: pin the SSH host key as \"<type> SHA256:<hash>\" (see backup-targets scan-host-key)")
	}
	auth := ssh.Password(secret)
	if strings.Contains(secret, "PRIVATE KEY-----") {
		signer, err := ssh.ParsePrivateKey([]byte(secret))
		if err != nil {
			return nil, errors.New("deviceconfig: the private key cannot be read (passphrases are not supported)")
		}
		auth = ssh.PublicKeys(signer)
	}
	cfg := &ssh.ClientConfig{
		User: s.Username, Auth: []ssh.AuthMethod{auth},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if key.Type() != algo || ssh.FingerprintSHA256(key) != fp {
				return errors.New("deviceconfig: the SSH host key does not match the pinned one")
			}
			return nil
		},
		HostKeyAlgorithms: []string{algo},
	}
	if algo == ssh.KeyAlgoRSA {
		cfg.HostKeyAlgorithms = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	addr := s.Address
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "22")
	}
	conn, err := dialer().DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("deviceconfig: connect: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("deviceconfig: ssh: %w", err)
	}
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close() //nolint:errcheck // nothing to flush
	sess, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("deviceconfig: ssh session: %w", err)
	}
	out, err := sess.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("deviceconfig: ssh pipe: %w", err)
	}
	if err := sess.Start("uci export"); err != nil {
		return nil, fmt.Errorf("deviceconfig: run uci export: %w", err)
	}
	data, err := readCapped(out, maxBytes)
	if err != nil {
		return nil, err
	}
	if err := sess.Wait(); err != nil {
		return nil, fmt.Errorf("deviceconfig: uci export: %w", err)
	}
	return data, nil
}

// routerOSHeader is the export timestamp line, which changes on every run.
var routerOSHeader = regexp.MustCompile(`(?m)^# .* by RouterOS .*\r?\n`)

// normalize drops parts that change without the configuration changing.
func normalize(kind string, data []byte) []byte {
	if kind == KindMikroTik {
		data = routerOSHeader.ReplaceAll(data, nil)
	}
	return data
}

// Fetch exports the current configuration of a device.
func Fetch(ctx context.Context, s store.DeviceConfigSource, secret string, maxBytes int64) ([]byte, error) {
	var (
		data []byte
		err  error
	)
	switch s.Kind {
	case KindOPNsense, KindMikroTik:
		data, err = fetchHTTP(ctx, s, secret, maxBytes)
	case KindOpenWrt:
		data, err = fetchSSH(ctx, s, secret, maxBytes)
	default:
		return nil, errors.New("deviceconfig: unknown device kind")
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("deviceconfig: the device returned an empty configuration")
	}
	return normalize(s.Kind, data), nil
}

package api

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/platformimport"
)

// guardedClientConfig describes an outbound client for caller-chosen hostnames. The address policy
// runs at dial time so DNS rebinding cannot reach an internal address.
type guardedClientConfig struct {
	policy       platformimport.NetworkPolicy
	tlsConf      *tls.Config
	remap        map[string]string
	dial, total  time.Duration
	maxRedirects int
}

// policyDialControl rejects a connection whose resolved address the policy blocks.
func policyDialControl(p platformimport.NetworkPolicy) func(network, address string, c syscall.RawConn) error {
	// ref: bdfb6ecca2e6
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return err
		}
		return p.Check(ip)
	}
}

// newGuardedClient is https only, never uses a proxy, and re-checks every redirect hop.
func newGuardedClient(cfg guardedClientConfig) *http.Client {
	dialer := &net.Dialer{Timeout: cfg.dial, Control: policyDialControl(cfg.policy)}
	conf := cfg.tlsConf
	if conf == nil {
		conf = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return &http.Client{
		Timeout: cfg.total,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if to, ok := cfg.remap[addr]; ok {
					addr = to
				}
				return dialer.DialContext(ctx, network, addr)
			},
			TLSHandshakeTimeout: cfg.dial,
			TLSClientConfig:     conf,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > cfg.maxRedirects {
				return errors.New("outbound: too many redirects")
			}
			if req.URL.Scheme != "https" {
				return errors.New("outbound: redirect leaves https")
			}
			return nil
		},
	}
}

package ingress

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// IPHostingSettings is the live ip hosting configuration, resolved each pass.
type IPHostingSettings struct {
	Mode         string
	Profile      string
	LANAddresses []string
	RenewAlert   time.Duration
}

// WithIPHosting serves the dashboard on the server's IP addresses when the
// resolved mode is not off. A nil addrs reads the host's own interfaces.
func WithIPHosting(settings func(context.Context) IPHostingSettings, addrs func() ([]ingress.InterfaceAddr, error)) Option {
	// ref: 73598f72e697
	if addrs == nil {
		addrs = ingress.HostInterfaceAddrs
	}
	return func(c *Controller) { c.ipHosting, c.interfaceAddrs = settings, addrs }
}

// planIPHosting returns the dashboard route for the instance's IP addresses and
// their certificate plan, or nils when ip hosting is off or has no address.
func (c *Controller) planIPHosting(ctx context.Context, settings store.IngressSettings, claimed map[string]string) (*ingress.ProxyRoute, *ingress.IPHosting, time.Duration) {
	if c.ipHosting == nil || c.dashboardDial == "" || settings.TLSTerminatedUpstream {
		return nil, nil, 0
	}
	s := c.ipHosting(ctx)
	wantPublic := s.Mode == runtimesettings.IPHostingPublic || s.Mode == runtimesettings.IPHostingBoth
	wantLAN := s.Mode == runtimesettings.IPHostingLAN || s.Mode == runtimesettings.IPHostingBoth
	if !wantPublic && !wantLAN {
		return nil, nil, 0
	}
	addrs, err := c.interfaceAddrs()
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: ip hosting cannot read network interfaces", slog.String("error", err.Error()))
	}
	plan := &ingress.IPHosting{Profile: s.Profile}
	var hosts []string
	claim := func(ip string) bool {
		if owner, taken := claimed[ip]; taken {
			c.logger.WarnContext(ctx, "ingress: ip address is already routed, skipping its dashboard route",
				slog.String("address", ip), slog.String("already_routed_to", owner))
			return false
		}
		claimed[ip] = dashboardRouteOwner
		hosts = append(hosts, ip)
		return true
	}
	if wantPublic {
		switch class := ingress.ClassifyNAT(c.publicHost, addrs); class {
		case ingress.NATDirect, ingress.NATForwarded:
			if ip := net.ParseIP(strings.TrimSpace(c.publicHost)).String(); claim(ip) {
				plan.PublicIPs = []string{ip}
			}
		default:
			c.logger.WarnContext(ctx, "ingress: ip hosting has no usable public IPv4 address", slog.String("nat", string(class)))
		}
	}
	if wantLAN {
		for _, ip := range ingress.LANAddresses(s.LANAddresses, addrs) {
			if claim(ip) {
				plan.LANIPs = append(plan.LANIPs, ip)
			}
		}
	}
	if len(hosts) == 0 {
		return nil, nil, 0
	}
	return &ingress.ProxyRoute{Hosts: hosts, BackendDial: c.dashboardDial, RequestHeaders: controlPlaneHopHeaders()}, plan, s.RenewAlert
}

// alertExpiringIPCerts reports a public IP certificate close to expiry through
// the ACME failure tracker, which alerting already watches.
func (c *Controller) alertExpiringIPCerts(ctx context.Context, plan *ingress.IPHosting, lead time.Duration, now time.Time) {
	if plan == nil || c.certStore == nil || lead <= 0 || len(plan.PublicIPs) == 0 {
		return
	}
	keys, err := c.certStore.ListCertStorageKeys(ctx, "certificates", true)
	if err != nil {
		c.logger.DebugContext(ctx, "ingress: ip certificate expiry check skipped", slog.String("error", err.Error()))
		return
	}
	for _, ip := range plan.PublicIPs {
		var latest time.Time
		for _, key := range keys {
			if strings.HasPrefix(key, "certificates/local/") || !strings.HasSuffix(key, "/"+ip+"/"+ip+".crt") {
				continue
			}
			if notAfter, ok := c.storedCertNotAfter(ctx, key); ok && notAfter.After(latest) {
				latest = notAfter
			}
		}
		if latest.IsZero() || latest.Sub(now) >= lead {
			continue
		}
		ingress.DefaultACMEFailures().Record(ingress.ACMEFailure{
			Identifier: ip, Renewal: true, At: now,
			Error: fmt.Sprintf("the IP certificate expires at %s and has not been renewed", latest.UTC().Format(time.RFC3339)),
		})
	}
}

func (c *Controller) storedCertNotAfter(ctx context.Context, key string) (time.Time, bool) {
	v, err := c.certStore.GetCertStorageValue(ctx, key)
	if err != nil {
		return time.Time{}, false
	}
	block, _ := pem.Decode(v.Value)
	if block == nil {
		return time.Time{}, false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}, false
	}
	return cert.NotAfter, true
}

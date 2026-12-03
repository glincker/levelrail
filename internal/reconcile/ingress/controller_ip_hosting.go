package ingress

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net"
	"path"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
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

// lanSourceRanges are the peers a LAN address answers: private and loopback
// space. Carrier grade NAT space is left out, since its neighbours are strangers.
var lanSourceRanges = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "::1/128", "fc00::/7"}

// planIPHosting returns the routes for the instance's IP addresses and their
// certificate plan, or nils when nothing is served on them. The addresses carry
// the dashboard when ip hosting is on, else the default app when there is one.
func (c *Controller) planIPHosting(ctx context.Context, settings store.IngressSettings, claimed map[string]string, def defaultAppPlan, now time.Time) ([]ingress.ProxyRoute, *ingress.IPHosting, time.Duration) {
	if c.ipHosting == nil {
		return nil, nil, 0
	}
	s := c.ipHosting(ctx)
	wantPublic := s.Mode == runtimesettings.IPHostingPublic || s.Mode == runtimesettings.IPHostingBoth
	wantLAN := s.Mode == runtimesettings.IPHostingLAN || s.Mode == runtimesettings.IPHostingBoth
	dashboard := c.dashboardDial != "" && (wantPublic || wantLAN)
	forApp := s.Mode == runtimesettings.IPHostingOff && def.source != nil
	if settings.TLSTerminatedUpstream || (!dashboard && !forApp) {
		c.saveIPHostingState(ctx, nil)
		return nil, nil, 0
	}
	if c.certStore == nil {
		c.logger.WarnContext(ctx, "ingress: ip hosting needs certificate storage, skipping")
		return nil, nil, 0
	}
	addrs, err := c.interfaceAddrs()
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: ip hosting cannot read network interfaces", slog.String("error", err.Error()))
	}
	owner, mode := dashboardRouteOwner, s.Mode
	if forApp {
		owner, mode, wantPublic = def.name, ipStateModeDefaultApp, true
	}
	plan := &ingress.IPHosting{Profile: s.Profile}
	claim := func(ip string) bool {
		if holder, taken := claimed[ip]; taken {
			c.logger.WarnContext(ctx, "ingress: ip address is already routed, skipping it",
				slog.String("address", ip), slog.String("already_routed_to", holder))
			return false
		}
		claimed[ip] = owner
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
			// A default app on a server with no public address is meant for its network.
			wantLAN = wantLAN || forApp
		}
	}
	if wantLAN {
		for _, ip := range ingress.LANAddresses(s.LANAddresses, addrs) {
			if claim(ip) {
				plan.LANIPs = append(plan.LANIPs, ip)
			}
		}
	}
	hosts := ipAddresses(plan)
	if len(hosts) == 0 {
		c.saveIPHostingState(ctx, nil)
		return nil, nil, 0
	}
	if plan.CAID, err = ingress.EnsureIPCA(ctx, c.certStore, hosts, now); err != nil {
		c.logger.WarnContext(ctx, "ingress: ip hosting has no certificate authority, skipping", slog.String("error", err.Error()))
		for _, ip := range hosts {
			delete(claimed, ip)
		}
		return nil, nil, 0
	}
	c.saveIPHostingState(ctx, &ingress.IPHostingState{Mode: mode, CAID: plan.CAID, PublicIPs: plan.PublicIPs, LANIPs: plan.LANIPs})
	if forApp {
		r := *def.source
		r.Hosts, r.NextSkew, r.ServerAddress = hosts, nil, true
		return []ingress.ProxyRoute{r}, plan, s.RenewAlert
	}
	var routes []ingress.ProxyRoute
	if len(plan.PublicIPs) > 0 {
		routes = append(routes, ingress.ProxyRoute{Hosts: plan.PublicIPs, BackendDial: c.dashboardDial, RequestHeaders: controlPlaneHopHeaders()})
	}
	if len(plan.LANIPs) > 0 {
		routes = append(routes, ingress.ProxyRoute{Hosts: plan.LANIPs, BackendDial: c.dashboardDial, RequestHeaders: controlPlaneHopHeaders(), SourceRanges: lanSourceRanges})
	}
	return routes, plan, s.RenewAlert
}

func ipAddresses(plan *ingress.IPHosting) []string {
	if plan == nil {
		return nil
	}
	return append(append([]string{}, plan.PublicIPs...), plan.LANIPs...)
}

func (c *Controller) saveIPHostingState(ctx context.Context, st *ingress.IPHostingState) {
	if c.certStore == nil {
		return
	}
	if err := ingress.SaveIPHostingState(ctx, c.certStore, st); err != nil {
		c.logger.WarnContext(ctx, "ingress: ip hosting state not saved", slog.String("error", err.Error()))
	}
}

// alertExpiringIPCerts reports a public IP certificate close to expiry through
// the ACME failure tracker, which alerting already watches, and drops records
// for addresses no longer served. The lead is capped below the normal renewal
// point, so a healthy certificate is never reported.
func (c *Controller) alertExpiringIPCerts(ctx context.Context, plan *ingress.IPHosting, lead time.Duration, claimed map[string]string, now time.Time) {
	if c.ipHosting == nil {
		return
	}
	failures := ingress.DefaultACMEFailures()
	failures.DropUnroutedIPs(func(ip string) bool { _, ok := claimed[ip]; return ok })
	if plan == nil || c.certStore == nil || lead <= 0 || len(plan.PublicIPs) == 0 {
		return
	}
	// One directory per issuer, then direct reads: no need to walk every certificate.
	issuers, err := c.certStore.ListCertStorageKeys(ctx, "certificates", false)
	if err != nil {
		c.logger.DebugContext(ctx, "ingress: ip certificate expiry check skipped", slog.String("error", err.Error()))
		return
	}
	for _, ip := range plan.PublicIPs {
		var latest *x509.Certificate
		for _, dir := range issuers {
			if issuer := path.Base(dir); issuer == "local" || ingress.IsIPCAKey(issuer) {
				continue
			}
			if cert, ok := c.storedCert(ctx, path.Join(dir, ip, ip+".crt")); ok && (latest == nil || cert.NotAfter.After(latest.NotAfter)) {
				latest = cert
			}
		}
		if latest == nil || latest.NotAfter.Sub(now) >= min(lead, alerting.CertRenewalOverdueLead(latest.NotAfter.Sub(latest.NotBefore))) {
			failures.ClearIPExpiry(ip)
			continue
		}
		// A real error from the certificate authority says more than this record.
		if f, ok := failures.Get(ip); ok && !f.IPExpiry {
			continue
		}
		failures.Record(ingress.ACMEFailure{
			Identifier: ip, Renewal: true, At: now, IPExpiry: true,
			Error: fmt.Sprintf("the IP certificate expires at %s and has not been renewed", latest.NotAfter.UTC().Format(time.RFC3339)),
		})
	}
}

func (c *Controller) storedCert(ctx context.Context, key string) (*x509.Certificate, bool) {
	v, err := c.certStore.GetCertStorageValue(ctx, key)
	if err != nil {
		return nil, false
	}
	block, _ := pem.Decode(v.Value)
	if block == nil {
		return nil, false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, false
	}
	return cert, true
}

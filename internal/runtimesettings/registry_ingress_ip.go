package runtimesettings

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Settings that serve the dashboard on the server's IP addresses.
const (
	KeyIngressIPHosting         = "ingress.ip_hosting"
	KeyIngressIPCertProfile     = "ingress.ip_cert_profile"
	KeyIngressIPLANAddresses    = "ingress.ip_lan_addresses"
	KeyIngressIPRenewAlertHours = "ingress.ip_renew_alert_hours"

	IPHostingOff    = "off"
	IPHostingPublic = "public"
	IPHostingLAN    = "lan"
	IPHostingBoth   = "both"
	IPLANAuto       = "auto"

	defaultIPCertProfile = "shortlived"
	defaultIPRenewAlert  = 48
	maxIPRenewAlert      = 144
	maxIPLANAddresses    = 16
)

var certProfilePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func init() {
	// ref: c876b8640d35
	Register(Definition{
		Key: KeyIngressIPHosting, Category: CategoryNetworking, Kind: KindString, Default: IPHostingOff,
		Env: "APP_INGRESS_IP_HOSTING", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		AllowedStrings: []string{IPHostingOff, IPHostingPublic, IPHostingLAN, IPHostingBoth},
		StrengthOrder:  []string{IPHostingBoth, IPHostingPublic, IPHostingLAN, IPHostingOff},
		Title:          "Dashboard on the server IP address",
		Description:    "Serve the dashboard over TLS on the server's IP address, for a server with no domain. public uses the public IPv4 address and, when ACME is on, asks the certificate authority for an IP certificate (not yet proven against a public authority) with this server's own CA as the fallback. lan uses private addresses with this server's own CA, which each browser must be told to trust, and answers only private and loopback sources. That CA is limited to the served addresses, so changing them creates a new one that must be trusted again. both does the two. Passkeys never work on an IP address. A saved change re-renders the ingress config at once, with no restart.",
	})
	Register(Definition{
		Key: KeyIngressIPCertProfile, Category: CategoryNetworking, Kind: KindString, Default: defaultIPCertProfile,
		Env: "APP_INGRESS_IP_CERT_PROFILE", Apply: ApplyLive, CheckValue: certProfileCheck,
		Title:       "IP certificate profile",
		Description: "The ACME certificate profile requested for a public IP address. Let's Encrypt issues IP certificates only under its short lived profile. A saved change re-renders the ingress config at once.",
	})
	Register(Definition{
		Key: KeyIngressIPLANAddresses, Category: CategoryNetworking, Kind: KindStringList, Default: IPLANAuto,
		Env: "APP_INGRESS_IP_LAN_ADDRESSES", Apply: ApplyLive, CheckItem: lanAddressCheck, CheckValue: lanAddressListCheck,
		Title:       "LAN addresses",
		Description: "Which private IPv4 addresses lan mode serves: auto picks them from this server's physical network interfaces, or list the addresses yourself. A saved change re-renders the ingress config at once.",
	})
	Register(Definition{
		Key: KeyIngressIPRenewAlertHours, Category: CategoryNetworking, Kind: KindInt, Default: strconv.Itoa(defaultIPRenewAlert),
		Env: "APP_INGRESS_IP_RENEW_ALERT_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(1, maxIPRenewAlert),
		Title:       "IP certificate renewal alert",
		Description: "Report a public IP certificate as failing to renew when it has fewer than this many hours left, from 1 to 144. These certificates last about six days. The value is capped below the normal renewal point, so a healthy certificate is never reported.",
	})
}

func certProfileCheck(v string) error {
	if !certProfilePattern.MatchString(v) {
		return errors.New("profile must be 1 to 32 lowercase letters, digits, - or _")
	}
	return nil
}

func lanAddressCheck(item string) error {
	if item == IPLANAuto {
		return nil
	}
	ip := net.ParseIP(item)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return fmt.Errorf("%q must be auto or a private IPv4 address", item)
	}
	return nil
}

func lanAddressListCheck(canonical string) error {
	items := listOf(canonical)
	if len(items) > maxIPLANAddresses {
		return fmt.Errorf("at most %d addresses are allowed", maxIPLANAddresses)
	}
	if len(items) > 1 && slices.Contains(items, IPLANAuto) {
		return errors.New("auto cannot be combined with listed addresses")
	}
	return nil
}

// IPHosting returns the ip hosting mode, off for anything unrecognised.
func (s *Service) IPHosting(ctx context.Context) string {
	switch v := s.String(ctx, KeyIngressIPHosting); v {
	case IPHostingPublic, IPHostingLAN, IPHostingBoth:
		return v
	}
	return IPHostingOff
}

// IPRenewAlert returns the renewal alert lead time forced into its range.
func (s *Service) IPRenewAlert(ctx context.Context) time.Duration {
	n := s.Int(ctx, KeyIngressIPRenewAlertHours)
	if n < 1 || n > maxIPRenewAlert {
		n = defaultIPRenewAlert
	}
	return time.Duration(n) * time.Hour
}

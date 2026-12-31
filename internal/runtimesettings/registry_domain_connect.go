package runtimesettings

import (
	"fmt"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Domain Connect settings (ADR 091). The feature is off by default and nothing
// leaves the install while it is off or while the signer URL is empty.
const (
	KeyDomainConnectEnabled       = "domainconnect.enabled"
	KeyDomainConnectSignerURL     = "domainconnect.signer_url"
	KeyDomainConnectProviderID    = "domainconnect.provider_id"
	KeyDomainConnectDiscoveryWait = "domainconnect.discovery_timeout"
	KeyDomainConnectCacheTTL      = "domainconnect.settings_cache_ttl"
	KeyDomainConnectFlowTTL       = "domainconnect.flow_ttl"
	KeyDomainConnectMaxResponse   = "domainconnect.max_response_bytes"
	KeyDomainConnectStartRate     = "domainconnect.start_rate_per_hour"
)

var domainConnectProviderID = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// domainConnectSignerURLCheck accepts empty (off), an https URL, or http on exactly localhost or 127.0.0.1 for development.
func domainConnectSignerURLCheck(v string) error {
	if v == "" {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("must be empty or an https URL without credentials, query or fragment")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if h := u.Hostname(); h == "localhost" || h == "127.0.0.1" {
			return nil
		}
	}
	return fmt.Errorf("must be https (http is allowed only for localhost and 127.0.0.1)")
}

func domainConnectProviderIDCheck(v string) error {
	if v == "" || domainConnectProviderID.MatchString(v) {
		return nil
	}
	return fmt.Errorf("must be empty or a provider id such as example.com")
}

func init() {
	cat := CategoryNetworking
	Register(Definition{
		Key: KeyDomainConnectEnabled, Category: cat, Kind: KindBool, Default: "false",
		Env: "APP_DOMAINCONNECT_ENABLED", Apply: ApplyLive,
		Title:       "Domain Connect: enabled",
		Description: "Offers a Connect with your DNS provider button that sets DNS records without an API token. Off by default. While it is off, nothing is looked up or sent anywhere.",
	})
	Register(Definition{
		Key: KeyDomainConnectSignerURL, Category: cat, Kind: KindString, Default: "",
		Env: "APP_DOMAINCONNECT_SIGNER_URL", Apply: ApplyLive, CheckValue: domainConnectSignerURLCheck,
		Title:       "Domain Connect: signer URL",
		Description: "Base URL of the service that signs Domain Connect requests. Empty keeps the feature inactive. Pressing the button sends the domain, the server address and the dashboard return URL to this service.",
	})
	Register(Definition{
		Key: KeyDomainConnectProviderID, Category: cat, Kind: KindString, Default: "",
		Env: "APP_DOMAINCONNECT_PROVIDER_ID", Apply: ApplyLive, CheckValue: domainConnectProviderIDCheck,
		Title:       "Domain Connect: provider id",
		Description: "The service provider id the signer and its published templates use. Empty keeps the feature inactive.",
	})
	Register(Definition{
		Key: KeyDomainConnectDiscoveryWait, Category: cat, Kind: KindDuration, Default: "4s",
		Env: "APP_DOMAINCONNECT_DISCOVERY_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(500*time.Millisecond, 30*time.Second),
		Title:       "Domain Connect: discovery timeout",
		Description: "How long the DNS provider lookup waits for the record and the settings answer.",
	})
	Register(Definition{
		Key: KeyDomainConnectCacheTTL, Category: cat, Kind: KindDuration, Default: "1h",
		Env: "APP_DOMAINCONNECT_SETTINGS_CACHE_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Domain Connect: provider cache lifetime",
		Description: "How long a discovered DNS provider answer is reused for the same domain.",
	})
	Register(Definition{
		Key: KeyDomainConnectFlowTTL, Category: cat, Kind: KindDuration, Default: "15m",
		Env: "APP_DOMAINCONNECT_FLOW_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, time.Hour),
		Title:       "Domain Connect: approval window",
		Description: "How long a started connection stays valid while you approve it at your DNS provider.",
	})
	Register(Definition{
		Key: KeyDomainConnectMaxResponse, Category: cat, Kind: KindInt, Default: "65536",
		Env: "APP_DOMAINCONNECT_MAX_RESPONSE_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(1024, 1<<20),
		Title:       "Domain Connect: largest provider answer (bytes)",
		Description: "Provider answers larger than this are refused.",
	})
	Register(Definition{
		Key: KeyDomainConnectStartRate, Category: cat, Kind: KindInt, Default: "20",
		Env: "APP_DOMAINCONNECT_START_RATE_PER_HOUR", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Domain Connect: starts per hour",
		Description: "How many connections one user may start per hour.",
	})
}

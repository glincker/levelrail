package runtimesettings

import (
	"fmt"
	"strings"
	"time"
)

// Keys for the Certificate Transparency watch of managed domains.
const (
	KeyCTWatchEnabled    = "ct_watch.enabled"
	KeyCTWatchInterval   = "ct_watch.interval"
	KeyCTWatchSourceURL  = "ct_watch.source_url"
	KeyCTWatchMaxDomains = "ct_watch.max_domains"
	KeyCTWatchMaxKB      = "ct_watch.max_response_kb"
)

// DefaultCTWatchSourceURL is the public search endpoint; %s is replaced by one managed domain.
const DefaultCTWatchSourceURL = "https://crt.sh/?q=%s&output=json&exclude=expired"

func ctSourceCheck(v string) error {
	// ref: fa82a02cf243
	u := strings.TrimSpace(v)
	if strings.Count(u, "%s") != 1 || (!strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://")) {
		return fmt.Errorf("value must be an http or https URL containing exactly one %%s for the domain")
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyCTWatchEnabled, Category: CategoryNetworking, Kind: KindBool, Default: "false",
		Env: "APP_CT_WATCH_ENABLED", Apply: ApplyLive,
		Title:       "Certificate Transparency watch",
		Description: "Look up each managed domain in a public Certificate Transparency search and raise an inbox item for a live certificate this server did not issue. Off by default because the managed domain names are sent to the search service.",
	})
	Register(Definition{
		Key: KeyCTWatchInterval, Category: CategoryNetworking, Kind: KindDuration, Default: "6h",
		Env: "APP_CT_WATCH_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Hour, 7*24*time.Hour),
		Title:       "Certificate Transparency watch interval",
		Description: "Time between Certificate Transparency checks, from 1h to 7d. The next wait uses a changed value.",
	})
	Register(Definition{
		Key: KeyCTWatchSourceURL, Category: CategoryNetworking, Kind: KindString, Default: DefaultCTWatchSourceURL,
		Env: "APP_CT_WATCH_SOURCE_URL", Apply: ApplyLive, CheckValue: ctSourceCheck,
		Title:       "Certificate Transparency search URL",
		Description: "URL template of a JSON search that returns logged certificates; %s is replaced by one managed domain. Only managed domain names are sent.",
	})
	Register(Definition{
		Key: KeyCTWatchMaxDomains, Category: CategoryNetworking, Kind: KindInt, Default: "50",
		Env: "APP_CT_WATCH_MAX_DOMAINS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 500),
		Title:       "Certificate Transparency domains per run",
		Description: "Most managed domains looked up in one run, from 1 to 500. Domains beyond the limit are skipped.",
	})
	Register(Definition{
		Key: KeyCTWatchMaxKB, Category: CategoryNetworking, Kind: KindInt, Default: "4096",
		Env: "APP_CT_WATCH_MAX_RESPONSE_KB", Apply: ApplyLive, CheckValue: intRangeCheck(64, 65536),
		Title:       "Certificate Transparency response limit (KB)",
		Description: "Largest search response read for one domain, from 64 to 65536 KB. A larger answer is refused.",
	})
}

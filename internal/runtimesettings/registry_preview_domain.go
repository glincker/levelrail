package runtimesettings

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Preview domain settings (ADR 090). The feature is off while previews.domain is empty.
const (
	KeyPreviewsDomain             = "previews.domain"
	KeyPreviewsDomainNameStyle    = "previews.domain_name_style"
	KeyPreviewsDomainReserved     = "previews.domain_reserved_labels"
	KeyPreviewsDomainCollisions   = "previews.domain_collision_attempts"
	KeyPreviewsDomainPrivateIP    = "previews.domain_private_ip"
	KeyPreviewsDomainResolverWait = "previews.domain_resolver_timeout"
	KeyPreviewsDomainCertWarnDays = "previews.domain_cert_warn_days"
	KeyPreviewsDomainProxied      = "previews.domain_proxied"
	KeyPreviewsDomainStateTTL     = "previews.domain_wildcard_state_ttl"
)

var previewDNSLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// previewDomainCheck accepts empty (off) or a lowercase host of at least two labels, with no wildcard.
func previewDomainCheck(canonical string) error {
	if canonical == "" {
		return nil
	}
	if len(canonical) > 253 {
		return fmt.Errorf("domain is longer than 253 characters")
	}
	labels := strings.Split(canonical, ".")
	if len(labels) < 2 {
		return fmt.Errorf("use a subdomain such as preview.example.com")
	}
	for _, l := range labels {
		if !previewDNSLabel.MatchString(l) {
			return fmt.Errorf("%q is not a valid lowercase DNS label", l)
		}
	}
	if suffix, _ := publicsuffix.PublicSuffix(canonical); suffix == canonical {
		return fmt.Errorf("%q is a public suffix, use a subdomain of a domain you own", canonical)
	}
	return nil
}

func previewReservedItemCheck(item string) error {
	if !previewDNSLabel.MatchString(item) {
		return fmt.Errorf("%q is not a valid lowercase DNS label", item)
	}
	return nil
}

func previewResolverTimeoutCheck(canonical string) error {
	d, err := time.ParseDuration(canonical)
	if err != nil || d < 200*time.Millisecond || d > time.Minute {
		return fmt.Errorf("duration must be between 200ms and 1m")
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyPreviewsDomain, Category: CategoryNetworking, Kind: KindString, Default: "",
		Env: "APP_PREVIEWS_DOMAIN", Apply: ApplyLive, CheckValue: previewDomainCheck,
		Title:       "Preview domain",
		Description: "A dedicated subdomain (for example preview.example.com) that gives every preview an automatic name under one wildcard certificate. Empty turns the feature off and keeps current preview hosts.",
	})
	Register(Definition{
		Key: KeyPreviewsDomainNameStyle, Category: CategoryNetworking, Kind: KindString, Default: "pr",
		Env: "APP_PREVIEWS_DOMAIN_NAME_STYLE", Apply: ApplyLive, AllowedStrings: []string{"pr", "branch", "readable"},
		Title:       "Preview name style",
		Description: "pr names a preview app-pr-N, branch uses the branch name, readable picks two stable words. A new style applies to new previews only.",
	})
	Register(Definition{
		Key: KeyPreviewsDomainReserved, Category: CategoryNetworking, Kind: KindStringList, Default: "www:api:mail:admin:dashboard:app:status",
		Env: "APP_PREVIEWS_DOMAIN_RESERVED_LABELS", Apply: ApplyLive, CheckItem: previewReservedItemCheck, EnvConvert: commaToColonList,
		Title:       "Reserved preview labels",
		Description: "Names a preview may never take under the preview domain. A hit gets a -preview suffix. The dashboard host label is always reserved too.",
	})
	Register(Definition{
		Key: KeyPreviewsDomainCollisions, Category: CategoryNetworking, Kind: KindInt, Default: "9",
		Env: "APP_PREVIEWS_DOMAIN_COLLISION_ATTEMPTS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 99),
		Title:       "Preview name collision attempts",
		Description: "How many numbered suffixes (-2, -3 and so on) are tried when a preview name is taken before the preview fails.",
	})
	Register(Definition{
		Key: KeyPreviewsDomainPrivateIP, Category: CategoryNetworking, Kind: KindString, Default: "warn",
		Env: "APP_PREVIEWS_DOMAIN_PRIVATE_IP", Apply: ApplyLive, AllowedStrings: []string{"warn", "block"},
		Title:       "Preview domain on a private address",
		Description: "warn shows a notice when the preview domain points at a private address. block refuses to set it up.",
	})
	Register(Definition{
		Key: KeyPreviewsDomainResolverWait, Category: CategoryNetworking, Kind: KindDuration, Default: "3s",
		Env: "APP_PREVIEWS_DOMAIN_RESOLVER_TIMEOUT", Apply: ApplyLive, CheckValue: previewResolverTimeoutCheck,
		Title:       "Preview domain resolver timeout",
		Description: "How long the resolver check waits for the sample preview name to answer.",
	})
	Register(Definition{
		Key: KeyPreviewsDomainCertWarnDays, Category: CategoryNetworking, Kind: KindInt, Default: "14",
		Env: "APP_PREVIEWS_DOMAIN_CERT_WARN_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 60),
		Title:       "Preview certificate warning",
		Description: "Days before the wildcard certificate expires when an alert fires.",
	})
	Register(Definition{
		Key: KeyPreviewsDomainProxied, Category: CategoryNetworking, Kind: KindBool, Default: "false",
		Env: "APP_PREVIEWS_DOMAIN_PROXIED", Apply: ApplyLive,
		Title:       "Proxy the preview wildcard record",
		Description: "Route the wildcard record through the DNS provider proxy. Ignored when the target is a private address.",
	})
	Register(Definition{
		Key: KeyPreviewsDomainStateTTL, Category: CategoryNetworking, Kind: KindDuration, Default: "10m",
		Env: "APP_PREVIEWS_DOMAIN_WILDCARD_STATE_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Preview wildcard state lifetime",
		Description: "How long a confirmed wildcard record is trusted without a fresh provider answer. A provider error keeps the last state for this long, then the wildcard certificate is dropped. Status reads reuse the answer for this long.",
	})
}

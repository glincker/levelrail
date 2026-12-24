package runtimesettings

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path"
	"strings"
)

// Edge inputs that used to be environment only.
const (
	KeyIngressTrustedProxies = "ingress.trusted_proxies"
	KeyIngressGeoIPDatabase  = "ingress.geoip_database"
	KeyIngressBotAgents      = "ingress.shield_bot_agents"
)

const (
	trustedPrivateRanges = "private_ranges"
	maxTrustedProxies    = 256
	maxShieldBotAgents   = 2000

	// A wider range than these is a mistake, not a proxy fleet.
	minTrustedBitsV4 = 8
	minTrustedBitsV6 = 16
	mappedV4Bits     = 96
)

var (
	uniqueLocalV6 = netip.MustParsePrefix("fc00::/7")
	mappedV4      = netip.MustParsePrefix("::ffff:0:0/96")
)

// commaListToJSON rewrites a comma, space or semicolon separated env value, since IPv6 breaks the colon form.
func commaListToJSON(raw string) (string, error) {
	// ref: 1926e17a4dbc
	b, err := json.Marshal(splitProxies(raw))
	if err != nil {
		return "", fmt.Errorf("encode list: %w", err)
	}
	return string(b), nil
}

func splitProxies(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == ';' })
}

// CheckTrustedProxies applies the rules of the trusted proxies setting to a comma separated list.
func CheckTrustedProxies(raw string) error {
	items := splitProxies(raw)
	for _, it := range items {
		if err := trustedProxyCheck(it); err != nil {
			return err
		}
	}
	return trustedProxyItemsCheck(items)
}

// TrustedProxiesWiden reports whether next trusts an entry that base does not.
func TrustedProxiesWiden(base, next string) bool {
	return listDropsItem(splitProxies(next), splitProxies(base))
}

func trustedProxyCheck(item string) error {
	if strings.EqualFold(item, trustedPrivateRanges) {
		return nil
	}
	return cidrOrIPCheck(item)
}

func trustedProxyListCheck(canonical string) error { return trustedProxyItemsCheck(listOf(canonical)) }

func tooWide(p netip.Prefix) bool {
	if p.Addr().Is4() {
		return p.Bits() < minTrustedBitsV4
	}
	if p.Overlaps(mappedV4) {
		return p.Bits() < mappedV4Bits+minTrustedBitsV4
	}
	private := uniqueLocalV6.Contains(p.Addr()) && p.Bits() >= uniqueLocalV6.Bits()
	return p.Bits() < minTrustedBitsV6 && !private
}

// trustedProxyItemsCheck refuses a range wide enough that ordinary clients could fake their address.
func trustedProxyItemsCheck(items []string) error {
	if len(items) > maxTrustedProxies {
		return fmt.Errorf("at most %d entries are allowed, got %d", maxTrustedProxies, len(items))
	}
	for _, it := range items {
		if p, err := netip.ParsePrefix(it); err == nil && tooWide(p) {
			return fmt.Errorf("%s is too wide; use /%d or narrower for IPv4 and /%d or narrower for IPv6", it, minTrustedBitsV4, minTrustedBitsV6)
		}
	}
	return nil
}

func geoDatabaseCheck(p string) error {
	if p == "" {
		return nil
	}
	if !path.IsAbs(p) || path.Clean(p) != p || !strings.EqualFold(path.Ext(p), ".mmdb") {
		return errors.New("must be the absolute path of an .mmdb file, without .. parts")
	}
	return nil
}

func shieldBotListCheck(canonical string) error {
	if n := len(listOf(canonical)); n > maxShieldBotAgents {
		return fmt.Errorf("at most %d entries are allowed, got %d", maxShieldBotAgents, n)
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyIngressTrustedProxies, Category: CategoryNetworking, Kind: KindStringList, Default: "",
		Env: "APP_INGRESS_TRUSTED_PROXIES", Apply: ApplyLive, Risk: RiskWeakensSecurity, AdditionIsWeaker: true,
		EnvConvert: commaListToJSON, CheckItem: trustedProxyCheck, CheckValue: trustedProxyListCheck,
		Title:       "Trusted proxies",
		Description: "IP addresses and CIDR ranges of the proxies in front of this server, or private_ranges. Only these may tell the ingress the real visitor address. Give a JSON array to include IPv6. A saved list replaces the one from the environment and from the edge settings; an empty saved list trusts nobody.",
	})
	Register(Definition{
		Key: KeyIngressGeoIPDatabase, Category: CategoryNetworking, Kind: KindString, Default: "",
		Env: "APP_GEOIP_DB", Apply: ApplyLive, Risk: RiskWeakensSecurity, ReplaceIsWeaker: true, CheckValue: geoDatabaseCheck,
		Title:       "GeoIP database",
		Description: "Absolute path on the server of a MaxMind or DB-IP country database (.mmdb) used by country rules. A change or a replaced file is loaded within one reconcile pass. Clearing it leaves country rules without a source unless a trusted proxy sends the country.",
	})
	Register(Definition{
		Key: KeyIngressBotAgents, Category: CategoryNetworking, Kind: KindStringList, Default: "",
		Apply: ApplyLive, Risk: RiskWeakensSecurity, RemovalIsWeaker: true, CheckItem: botPatternCheck, CheckValue: shieldBotListCheck,
		Title:       "Shield bot list",
		Description: "User-Agent fragments, case-insensitive, that replace the built-in bad bot list for every shielded domain, 3 to 64 printable characters each. Empty uses the file named by APP_SHIELD_BOT_LIST_FILE, else the built-in list.",
	})
}

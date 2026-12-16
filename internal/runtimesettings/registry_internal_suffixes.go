package runtimesettings

import (
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// KeyIngressInternalSuffixes lists private DNS zones that never get a public certificate.
const KeyIngressInternalSuffixes = "ingress.internal_suffixes"

var internalSuffixPattern = regexp.MustCompile(`^(\*\.|\.)?[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*\.?$`)

func internalSuffixCheck(item string) error {
	// ref: eeb15fa8c6a9
	if len(item) > 253 || !internalSuffixPattern.MatchString(item) {
		return fmt.Errorf("%q is not a DNS suffix such as corp.example.net", item)
	}
	name := strings.ToLower(strings.Trim(strings.TrimPrefix(item, "*."), "."))
	if a, err := idna.Lookup.ToASCII(name); err == nil {
		name = a
	}
	if suffix, icann := publicsuffix.PublicSuffix(name); icann && suffix == name {
		return fmt.Errorf("%q is a public suffix: every name under it would lose its public certificate", item)
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyIngressInternalSuffixes, Category: CategoryNetworking, Kind: KindStringList, Default: "",
		Apply: ApplyLive, CheckItem: internalSuffixCheck,
		Title:       "Internal DNS suffixes",
		Description: "Comma list of private DNS suffixes (for example intra.example.net). Hosts under them never go to a public certificate authority and get an internal certificate, like .internal and .lan names. A host under a newly added suffix switches from its public certificate to the internal one unless an own certificate covers it. A saved change re-renders the ingress config at once, with no restart.",
	})
}

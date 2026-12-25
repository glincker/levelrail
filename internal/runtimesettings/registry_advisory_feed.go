package runtimesettings

import (
	"encoding/base64"
	"errors"
	"net/url"
	"path"
	"strings"
)

// Advisory feed source and the key that signs it.
const (
	KeyAdvisoryFeed    = "security.advisory_feed"
	KeyAdvisoryFeedKey = "security.advisory_feed_pubkey"
)

const ed25519PublicKeyBytes = 32

func advisoryFeedCheck(v string) error {
	// ref: 555228b66e64
	if v == "" {
		return nil
	}
	if strings.Contains(v, "://") {
		u, err := url.Parse(v)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return errors.New("must be an https URL without credentials, or an absolute file path")
		}
		return nil
	}
	if !path.IsAbs(v) || path.Clean(v) != v {
		return errors.New("must be an https URL, or an absolute file path without .. parts")
	}
	return nil
}

func advisoryKeyCheck(v string) error {
	if v == "" {
		return nil
	}
	if raw, err := base64.StdEncoding.DecodeString(v); err != nil || len(raw) != ed25519PublicKeyBytes {
		return errors.New("must be a base64 ed25519 public key of 32 bytes")
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyAdvisoryFeed, Category: CategorySecurity, Kind: KindString, Default: "",
		Env: "APP_ADVISORY_FEED", Apply: ApplyLive, Risk: RiskWeakensSecurity, ReplaceIsWeaker: true, CheckValue: advisoryFeedCheck,
		Title:       "Security advisory feed",
		Description: "An https URL or an absolute file path on the server with the advisory feed that running images are checked against. Empty turns advisories off. The next check uses a changed value.",
	})
	Register(Definition{
		Key: KeyAdvisoryFeedKey, Category: CategorySecurity, Kind: KindString, Default: "",
		Env: "APP_ADVISORY_FEED_PUBKEY", Apply: ApplyLive, Risk: RiskWeakensSecurity, ReplaceIsWeaker: true, CheckValue: advisoryKeyCheck,
		Title:       "Security advisory feed key",
		Description: "Base64 ed25519 public key that must have signed the advisory feed. With a key set, a feed with a missing or wrong signature is refused. Empty accepts an unsigned feed and marks it as unsigned.",
	})
}

package runtimesettings

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

// KeyProvidersHostingerAPIBaseURL is where the Hostinger client sends its calls.
const KeyProvidersHostingerAPIBaseURL = "providers.hostinger.api_base_url"

// DefaultHostingerAPIBaseURL is the public Hostinger API.
const DefaultHostingerAPIBaseURL = "https://developers.hostinger.com"

// customHostingerBaseEnv is a dev-only switch, read once at boot, that lets the base URL point at a local fake.
const customHostingerBaseEnv = "APP_PROVIDERS_ALLOW_CUSTOM_API_BASE"

var allowCustomHostingerBase = os.Getenv(customHostingerBaseEnv) == "1"

// HostingerBaseURLPermitted is the one rule for where the account token may be sent.
func HostingerBaseURLPermitted(v string) bool {
	// ref: 3a65a4b7d46a
	v = strings.TrimRight(strings.TrimSpace(v), "/")
	if strings.EqualFold(v, DefaultHostingerAPIBaseURL) {
		return true
	}
	if !allowCustomHostingerBase {
		return false
	}
	u, err := url.Parse(v)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

// hostingerBaseURLCheck keeps the account token on the public Hostinger API unless the dev switch is set at boot.
func hostingerBaseURLCheck(v string) error {
	if !HostingerBaseURLPermitted(v) {
		return fmt.Errorf("value must be %s", DefaultHostingerAPIBaseURL)
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyProvidersHostingerAPIBaseURL, Category: CategoryExperimental, Kind: KindString, Default: DefaultHostingerAPIBaseURL,
		Env: "APP_PROVIDERS_HOSTINGER_API_BASE_URL", Apply: ApplyLive, CheckValue: hostingerBaseURLCheck,
		Title:       "Hostinger: API base URL",
		Description: "Address of the Hostinger API that connected Hostinger accounts call. It is fixed to the public address, because the account token is sent there. Only a development build started with the dev switch may change it.",
	})
}

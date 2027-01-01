package runtimesettings

import (
	"errors"
	"net/url"
	"strings"
)

// Keys for the anonymous install ping (docs/install-ping.md).
const (
	KeyInstallPing    = "telemetry.install_ping"
	KeyInstallPingURL = "telemetry.install_ping_url"
)

func checkInstallPingURL(canonical string) error {
	// ref: c72960a06a3e
	v := strings.TrimSpace(canonical)
	if v == "" {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return errors.New("value must be an https URL without credentials")
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyInstallPing, Category: CategoryObservability, Kind: KindBool, Default: "true",
		Env: "APP_TELEMETRY_INSTALL_PING", Apply: ApplyLive,
		Title:       "Anonymous install ping",
		Description: "Send a daily ping with a random instance id, version, OS, architecture and install method. Nothing is sent while the ping URL is empty. DO_NOT_TRACK=1 and LEVELRAIL_TELEMETRY=off also turn it off.",
	})
	Register(Definition{
		Key: KeyInstallPingURL, Category: CategoryObservability, Kind: KindString, Default: "",
		Env: "LEVELRAIL_TELEMETRY_URL", Apply: ApplyLive, CheckValue: checkInstallPingURL,
		Title:       "Install ping URL",
		Description: "HTTPS endpoint that receives the anonymous install ping. Empty sends nothing.",
	})
}

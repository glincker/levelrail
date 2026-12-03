package runtimesettings

import (
	"errors"
	"regexp"
	"time"
)

// Settings for the app that receives plain IP and unmatched host requests.
const (
	KeyIngressDefaultApp          = "ingress.default_app"
	KeyIngressDefaultAppApplyWait = "ingress.default_app_apply_wait"
)

var defaultAppNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

func init() {
	// ref: 13b953c05109
	Register(Definition{
		Key: KeyIngressDefaultApp, Category: CategoryNetworking, Kind: KindString, Default: "",
		Env: "APP_INGRESS_DEFAULT_APP", Apply: ApplyLive, Risk: RiskWeakensSecurity, NonEmptyIsWeaker: true, CheckValue: defaultAppCheck,
		Title:       "Default app",
		Description: "The app that answers requests for the server's IP address and for hostnames nothing else claims, in place of ingress.unmatched_mode. Empty is off. Dashboard, registry, status page and other apps' hostnames and certificate challenge paths are never taken over. The app's domain access controls apply. It cannot be combined with ingress.ip_hosting. A saved change re-renders the ingress config at once.",
	})
	Register(Definition{
		Key: KeyIngressDefaultAppApplyWait, Category: CategoryNetworking, Kind: KindDuration, Default: "20s",
		Env: "APP_INGRESS_DEFAULT_APP_APPLY_WAIT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 2*time.Minute),
		Title:       "Default app apply wait",
		Description: "How long setting the default app waits for the ingress to apply it before reverting, from 1s to 2m.",
	})
}

func defaultAppCheck(v string) error {
	if v != "" && !defaultAppNamePattern.MatchString(v) {
		return errors.New("value must be an app name, or empty for off")
	}
	return nil
}

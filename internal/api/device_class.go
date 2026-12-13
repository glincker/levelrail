package api

import "strings"

// Device class values shown next to a signed-in session.
const (
	DeviceClassDesktop = "desktop"
	DeviceClassTablet  = "tablet"
	DeviceClassMobile  = "mobile"
	DeviceClassCLI     = "cli"
	DeviceClassAPI     = "api"
)

// deviceClassFromUserAgent buckets a User-Agent into one fixed word; it never echoes requester text.
func deviceClassFromUserAgent(ua string) string {
	switch clientKindFromUserAgent(ua) {
	case ClientKindCLI, ClientKindMCP:
		return DeviceClassCLI
	case ClientKindAPI:
		return DeviceClassAPI
	}
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "ipad"), strings.Contains(lower, "tablet"):
		return DeviceClassTablet
	case strings.Contains(lower, "iphone"), strings.Contains(lower, "ipod"):
		return DeviceClassMobile
	case strings.Contains(lower, "android"):
		// Android phones say "Mobile", tablets leave it out.
		if strings.Contains(lower, "mobile") {
			return DeviceClassMobile
		}
		return DeviceClassTablet
	}
	return DeviceClassDesktop
}

// deviceClassFromLabel is for trusted browsers, which keep only the fixed label, not the User-Agent.
func deviceClassFromLabel(label string) string {
	switch {
	case label == "":
		return ""
	case label == "Command line client", label == "MCP client":
		return DeviceClassCLI
	case strings.HasSuffix(label, " on iOS"), strings.HasSuffix(label, " on Android"):
		return DeviceClassMobile
	}
	return DeviceClassDesktop
}

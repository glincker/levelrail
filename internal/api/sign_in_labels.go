package api

import (
	"net"
	"strings"
	"unicode"
)

const (
	unknownBrowserLabel = "Unknown browser"
	maxSignInTextLen    = 64

	desktopUserAgentPrefix = "levelrail-desktop/"
	desktopClientLabel     = "Desktop app"
	cliClientLabel         = "Command line client"
	mcpClientLabel         = "MCP client"
)

var signInClientNames = map[string]string{
	desktopClientLabel: "desktop", cliClientLabel: "cli", mcpClientLabel: "mcp",
	"Edge": "edge", "Opera": "opera", "Firefox": "firefox", "Chrome": "chrome", "Safari": "safari", "curl": "curl",
}

// Checked in order: Edge and Opera carry a Chrome token, Chrome carries Safari.
var browserLabelRules = []struct{ token, label string }{
	{"edg/", "Edge"},
	{"opr/", "Opera"},
	{"firefox/", "Firefox"},
	{"fxios/", "Firefox"},
	{"crios/", "Chrome"},
	{"chrome/", "Chrome"},
	{"safari/", "Safari"},
	{"curl/", "curl"},
}

// iPad and iPhone user agents also say "Mac OS X", so iOS comes first.
var osLabelRules = []struct{ token, label string }{
	{"windows", "Windows"},
	{"iphone", "iOS"},
	{"ipad", "iOS"},
	{"android", "Android"},
	{"cros", "ChromeOS"},
	{"mac os x", "macOS"},
	{"macintosh", "macOS"},
	{"linux", "Linux"},
}

// browserLabel turns a raw User-Agent into "Browser on OS" built only from
// fixed words, so a requester cannot put their own text in front of the
// account owner.
func browserLabel(ua string) string {
	lower := strings.ToLower(ua)
	if strings.HasPrefix(ua, desktopUserAgentPrefix) {
		return withOSLabel(desktopClientLabel, lower)
	}
	switch clientKindFromUserAgent(ua) {
	case ClientKindCLI:
		return cliClientLabel
	case ClientKindMCP:
		return mcpClientLabel
	}
	browser := unknownBrowserLabel
	for _, r := range browserLabelRules {
		if strings.Contains(lower, r.token) {
			browser = r.label
			break
		}
	}
	return withOSLabel(browser, lower)
}

func withOSLabel(client, lowerUA string) string {
	for _, r := range osLabelRules {
		if strings.Contains(lowerUA, r.token) {
			return client + " on " + r.label
		}
	}
	return client
}

// signInClientName reads the client back from a stored browserLabel. Only the fixed
// names below come out, anything else is unknown (empty).
func signInClientName(label string) string {
	client, _, _ := strings.Cut(label, " on ")
	return signInClientNames[client]
}

// safeSignInText makes stored requester context safe to show in an email
// or the dashboard: no control characters or newlines, no URLs, capped.
func safeSignInText(s string) string {
	var b strings.Builder
	for _, field := range strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		lower := strings.ToLower(field)
		if strings.Contains(lower, "://") || strings.HasPrefix(lower, "www.") || strings.ContainsAny(field, "<>@") {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(field)
	}
	out := []rune(b.String())
	if len(out) > maxSignInTextLen {
		out = out[:maxSignInTextLen]
	}
	return string(out)
}

// safeSignInIP shows an address only when it parses as one.
func safeSignInIP(ip string) string {
	if parsed := net.ParseIP(strings.TrimSpace(ip)); parsed != nil {
		return parsed.String()
	}
	return "unknown address"
}

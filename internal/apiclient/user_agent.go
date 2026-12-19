package apiclient

import (
	"fmt"
	"net/http"
	"runtime"
	"strings"
)

// userAgentTransport sets a User-Agent on requests that carry none, so a call
// built without one does not go out as Go-http-client, which an ingress bot
// list can refuse.
type userAgentTransport struct {
	base http.RoundTripper
	ua   string
}

// UserAgentTransport wraps base so every request without a User-Agent gets ua.
// A nil base means http.DefaultTransport and an empty ua leaves base unchanged.
func UserAgentTransport(base http.RoundTripper, ua string) http.RoundTripper {
	// ref: bb5632737d93
	if ua == "" {
		return base
	}
	if base == nil {
		base = http.DefaultTransport
	}
	return userAgentTransport{base: base, ua: ua}
}

func (t userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") != "" {
		return t.base.RoundTrip(req)
	}
	clone := req.Clone(req.Context())
	clone.Header.Set("User-Agent", t.ua)
	return t.base.RoundTrip(clone)
}

// CLIUserAgent is the CLI's User-Agent: the stable "levelrail-cli/" prefix the
// server keys on, then the platform in a comment so a firewall log names the client.
func CLIUserAgent(version string) string {
	if strings.TrimSpace(version) == "" {
		version = "dev"
	}
	return fmt.Sprintf("levelrail-cli/%s (%s/%s)", version, runtime.GOOS, runtime.GOARCH)
}

// firewallDenyBody is the plain text the ingress firewall writes on a block.
const firewallDenyBody = "Access denied."

// goDefaultUserAgent is what net/http sends when a request sets no User-Agent.
const goDefaultUserAgent = "Go-http-client/1.1"

// FirewallBlock marks a request the instance's ingress firewall refused before
// it reached the API. UserAgent is the one the request carried.
type FirewallBlock struct {
	UserAgent string
}

// FirewallBlockOf returns the block when resp is the firewall's plain text 403,
// nil for anything else, so a JSON 403 for a missing token ability is never matched.
func FirewallBlockOf(resp *http.Response, body []byte) *FirewallBlock {
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		return nil
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") || strings.TrimSpace(string(body)) != firewallDenyBody {
		return nil
	}
	ua := ""
	if resp.Request != nil {
		ua = resp.Request.Header.Get("User-Agent")
	}
	if ua == "" {
		ua = goDefaultUserAgent
	}
	return &FirewallBlock{UserAgent: ua}
}

// Explain gives the cause and the places to look, for prog's error output.
func (b *FirewallBlock) Explain(prog string) (why string, next []string) {
	why = fmt.Sprintf("the instance's ingress firewall blocked this request (bot list or IP rule), not the token; it was sent with User-Agent %q", b.UserAgent)
	return why, []string{
		"check Firewall, Bot management in the dashboard",
		prog + " firewall ingress bots show",
		prog + " firewall ingress rules list",
	}
}

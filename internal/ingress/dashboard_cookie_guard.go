package ingress

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func init() {
	// ref: af748faf1666
	caddy.RegisterModule(dashboardCookieGuardModule{})
}

// dashboardCookies are the sign-in cookies the dashboard and its auth gate use.
// Cookies ignore ports, so an app on the server's address would otherwise see them.
var dashboardCookies = []string{
	"session_token", "authx_session", "theauth_session",
	"oauth_binding", "theauth_oauth_state", "saml_flow", "theauth_webauthn_chal",
	"login_code_binding", "login_approval_binding", "trusted_device", "theauth_trusted_device",
	"gate_session", "gate_state",
}

// IsDashboardCookie reports whether name is one of the dashboard's sign-in cookies, prefixed or not.
func IsDashboardCookie(name string) bool {
	if rest, ok := strings.CutPrefix(name, "__Host-"); ok {
		name = rest
	} else if rest, ok := strings.CutPrefix(name, "__Secure-"); ok {
		name = rest
	}
	return slices.Contains(dashboardCookies, name)
}

// DashboardCookieGuardHandler is the wire shape of the levelrail_dashboard_cookie_guard handler.
type DashboardCookieGuardHandler struct {
	Handler string `json:"handler"`
}

// NewDashboardCookieGuardHandler keeps dashboard cookies away from an app.
func NewDashboardCookieGuardHandler() DashboardCookieGuardHandler {
	return DashboardCookieGuardHandler{Handler: "levelrail_dashboard_cookie_guard"}
}

type dashboardCookieGuardModule struct{}

func (dashboardCookieGuardModule) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.levelrail_dashboard_cookie_guard",
		New: func() caddy.Module { return new(dashboardCookieGuardModule) },
	}
}

func (dashboardCookieGuardModule) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	stripRequestCookies(r.Header)
	g := &cookieGuardWriter{ResponseWriterWrapper: &caddyhttp.ResponseWriterWrapper{ResponseWriter: w}}
	err := next.ServeHTTP(g, r)
	// Covers a response nothing wrote yet, which the server sends after we return.
	stripSetCookies(w.Header())
	return err
}

// stripRequestCookies removes dashboard cookies and leaves every other pair byte for byte.
func stripRequestCookies(h http.Header) {
	lines := h.Values("Cookie")
	if len(lines) == 0 {
		return
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		parts := strings.Split(line, ";")
		kept := slices.DeleteFunc(slices.Clone(parts), func(p string) bool { return IsDashboardCookie(cookiePairName(p)) })
		if len(kept) == len(parts) {
			out = append(out, line)
		} else if v := strings.TrimSpace(strings.Join(kept, ";")); v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		h.Del("Cookie")
		return
	}
	h["Cookie"] = out
}

// cookiePairName is the name a server reads from pair. A nameless cookie is sent
// as its bare value, so "=name=v" reaches a server as the cookie name.
func cookiePairName(pair string) string {
	pair = strings.TrimLeft(pair, "= \t\r\n")
	name, _, _ := strings.Cut(pair, "=")
	return strings.TrimSpace(name)
}

func stripSetCookies(h http.Header) {
	lines := h.Values("Set-Cookie")
	blocked := func(line string) bool {
		pair, _, _ := strings.Cut(line, ";")
		return IsDashboardCookie(cookiePairName(pair))
	}
	if !slices.ContainsFunc(lines, blocked) {
		return
	}
	if kept := slices.DeleteFunc(slices.Clone(lines), blocked); len(kept) > 0 {
		h["Set-Cookie"] = kept
		return
	}
	h.Del("Set-Cookie")
}

// cookieGuardWriter filters Set-Cookie on every path that can send headers.
type cookieGuardWriter struct {
	*caddyhttp.ResponseWriterWrapper
}

func (g *cookieGuardWriter) WriteHeader(code int) {
	stripSetCookies(g.Header())
	g.ResponseWriterWrapper.WriteHeader(code)
}

func (g *cookieGuardWriter) Write(p []byte) (int, error) {
	stripSetCookies(g.Header())
	return g.ResponseWriterWrapper.Write(p)
}

func (g *cookieGuardWriter) ReadFrom(r io.Reader) (int64, error) {
	stripSetCookies(g.Header())
	return g.ResponseWriterWrapper.ReadFrom(r)
}

func (g *cookieGuardWriter) FlushError() error {
	stripSetCookies(g.Header())
	return http.NewResponseController(g.ResponseWriter).Flush()
}

func (g *cookieGuardWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	stripSetCookies(g.Header())
	return http.NewResponseController(g.ResponseWriter).Hijack()
}

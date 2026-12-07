package ingress

import (
	"net"
	"net/http"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"

	"github.com/glincker/levelrail/internal/tunnelpeer"
)

func init() {
	// ref: 49f2d4ea61e4
	caddy.RegisterModule(tunnelClientModule{})
}

// TunnelClientHandler is the wire shape of the levelrail_tunnel_client handler.
type TunnelClientHandler struct {
	Handler string `json:"handler"`
}

// tunnelClientModule restores the visitor address on requests from the tunnel
// connector. It is per peer, unlike Caddy's server-wide client_ip_headers.
type tunnelClientModule struct{}

func (tunnelClientModule) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.levelrail_tunnel_client",
		New: func() caddy.Module { return new(tunnelClientModule) },
	}
}

func (tunnelClientModule) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	applyTunnelClient(r)
	return next.ServeHTTP(w, r)
}

// applyTunnelClient rewrites the request in place so every later matcher,
// limit, log and upstream header sees the visitor.
func applyTunnelClient(r *http.Request) {
	visitor, ok := tunnelpeer.Visitor(r.Context(), r.RemoteAddr, r.Header.Values(tunnelpeer.Header))
	if !ok {
		// Operator-listed proxies keep their own header; anyone else's is forged.
		if trusted, _ := caddyhttp.GetVar(r.Context(), caddyhttp.TrustedProxyVarKey).(bool); !trusted {
			r.Header.Del(tunnelpeer.Header)
		}
		return
	}
	_, port, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		port = "0"
	}
	r.RemoteAddr = net.JoinHostPort(visitor.String(), port)
	caddyhttp.SetVar(r.Context(), caddyhttp.ClientIPVarKey, visitor.String())
	// The proxy then starts the chain at the visitor.
	r.Header.Del(headerForwardedFor)
}

var _ caddyhttp.MiddlewareHandler = (*tunnelClientModule)(nil)

package ingress

import (
	"io"
	"net/http"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"

	"github.com/glincker/levelrail/internal/probemark"
)

func init() {
	// ref: af0ca20a1e4b
	caddy.RegisterModule(platformProbeModule{})
}

// PlatformProbeHandler answers the platform's own probes of a sleeping app
// without starting it. It sits behind the route's access controls.
type PlatformProbeHandler struct {
	Handler string `json:"handler"`
}

// NewPlatformProbeHandler builds the handler.
func NewPlatformProbeHandler() PlatformProbeHandler {
	return PlatformProbeHandler{Handler: "platform_probe"}
}

type platformProbeModule struct{}

func (platformProbeModule) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.platform_probe",
		New: func() caddy.Module { return new(platformProbeModule) },
	}
}

func (platformProbeModule) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	if !probemark.Consume(r) {
		return next.ServeHTTP(w, r)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "asleep, wakes on the next request\n")
	return nil
}

var (
	_ caddyhttp.MiddlewareHandler = platformProbeModule{}
	_ caddy.Module                = platformProbeModule{}
)

// asleepBotRoutes answers the files crawlers and browsers fetch unasked.
func asleepBotRoutes(hidden bool) SubrouteHandler {
	robots := StaticResponseHandler{
		Handler: "static_response", StatusCode: http.StatusOK, Body: "User-agent: *\nDisallow:\n",
		Headers: map[string][]string{"Content-Type": {"text/plain; charset=utf-8"}},
	}
	if hidden {
		robots = NewHiddenRobotsResponse()
	}
	read := []string{http.MethodGet, http.MethodHead}
	return SubrouteHandler{Handler: "subroute", Routes: []Route{
		{Match: []Matcher{{Path: []string{"/robots.txt"}, Method: read}}, Handle: []any{robots}},
		{Match: []Matcher{{Path: []string{"/favicon.ico"}, Method: read}}, Handle: []any{StaticResponseHandler{Handler: "static_response", StatusCode: http.StatusNotFound}}},
	}}
}

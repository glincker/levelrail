// Package credbroker is a small reverse proxy that adds one credential header to requests for one
// upstream host, so the app calling it never holds the real key.
package credbroker

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
)

// Environment variable names the broker process reads.
const (
	EnvListen    = "APP_BROKER_LISTEN"
	EnvRoutes    = "APP_BROKER_ROUTES"
	EnvSecretDir = "APP_BROKER_SECRET_DIR" //nolint:gosec // a directory variable name, not a credential
)

// NameRe is the shape of a route name: it becomes a path segment and a secret file name.
var NameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

// Route is one upstream and the header that carries its credential. It holds no secret value.
type Route struct {
	Name        string `json:"name"`
	Upstream    string `json:"upstream"`
	Header      string `json:"header"`
	ValuePrefix string `json:"value_prefix,omitempty"`
}

// Handler serves /<route name>/<path> by forwarding to that route's upstream with the credential added.
type Handler struct {
	routes    map[string]*route
	secretDir string
	logger    *slog.Logger
}

type route struct {
	Route
	target   *url.URL
	proxy    *httputil.ReverseProxy
	requests atomic.Int64
}

// New builds a Handler. Secrets are read per request from secretDir/<route name>, so a rotated value
// applies without a restart and nothing secret lives in the process environment.
func New(routes []Route, secretDir string, transport http.RoundTripper, logger *slog.Logger) (*Handler, error) {
	// ref: 90b8fada11c3
	h := &Handler{routes: map[string]*route{}, secretDir: secretDir, logger: logger}
	for _, r := range routes {
		if !NameRe.MatchString(r.Name) {
			return nil, fmt.Errorf("credbroker: invalid route name %q", r.Name)
		}
		if _, dup := h.routes[r.Name]; dup {
			return nil, fmt.Errorf("credbroker: duplicate route %q", r.Name)
		}
		target, err := url.Parse(r.Upstream)
		if err != nil || target.Scheme != "https" || target.Hostname() == "" || target.User != nil {
			return nil, fmt.Errorf("credbroker: route %q needs an https upstream", r.Name)
		}
		if r.Header == "" {
			return nil, fmt.Errorf("credbroker: route %q needs a header", r.Name)
		}
		rt := &route{Route: r, target: target}
		rt.proxy = &httputil.ReverseProxy{
			Rewrite:   func(pr *httputil.ProxyRequest) { h.rewrite(rt, pr) },
			Transport: transport,
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				// The error text can name the upstream address but never carries headers.
				logger.Warn("credential broker upstream failed", slog.String("route", rt.Name), slog.String("error", err.Error()))
				http.Error(w, "upstream unavailable", http.StatusBadGateway)
			},
		}
		h.routes[r.Name] = rt
	}
	return h, nil
}

func (h *Handler) rewrite(rt *route, pr *httputil.ProxyRequest) {
	rest := strings.TrimPrefix(pr.In.URL.Path, "/"+rt.Name)
	joined := path.Join("/", rt.target.Path, rest)
	// A cleaned path that left the upstream base would let a ".." step out of the declared prefix.
	if base := strings.TrimSuffix(path.Clean("/"+rt.target.Path), "/"); base != "" && joined != base && !strings.HasPrefix(joined, base+"/") {
		joined = base
	}
	out := pr.Out
	out.URL.Scheme = rt.target.Scheme
	out.URL.Host = rt.target.Host
	out.URL.Path = joined
	out.URL.RawPath = ""
	out.Host = rt.target.Host
	out.Header.Del(rt.Header)
	out.Header.Del("Proxy-Authorization")
	if value, err := h.secret(rt.Name); err == nil {
		out.Header.Set(rt.Header, rt.ValuePrefix+value)
	} else {
		// No header is sent: the upstream refuses the call and the app sees the real status.
		h.logger.Warn("credential broker has no secret", slog.String("route", rt.Name))
	}
}

func (h *Handler) secret(name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(h.secretDir, name)) //nolint:gosec // name is validated by NameRe
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(b))
	if v == "" || strings.ContainsAny(v, "\r\n\x00") {
		return "", errors.New("credbroker: unusable secret")
	}
	return v, nil
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	seg := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)[0]
	rt, ok := h.routes[seg]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if _, err := h.secret(rt.Name); err != nil {
		http.Error(w, "credential not available", http.StatusServiceUnavailable)
		return
	}
	rt.requests.Add(1)
	rt.proxy.ServeHTTP(w, r)
}

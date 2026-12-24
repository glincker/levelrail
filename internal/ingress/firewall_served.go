package ingress

import (
	"errors"
	"io"
	"net/http"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"

	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/trafficclass"
)

// cacheOutcomeVar carries the edge cache's own result, since an app may send its own X-Cache.
const cacheOutcomeVar = "levelrail_fw_cache"

func markCacheOutcome(r *http.Request, o edgefw.CacheOutcome) {
	// ref: a1d90f687a1d
	caddyhttp.SetVar(r.Context(), cacheOutcomeVar, o)
}

// edgeRecorder notes the final status and content type without touching the body.
type edgeRecorder struct {
	*caddyhttp.ResponseWriterWrapper
	status      int
	contentType string
}

func newEdgeRecorder(w http.ResponseWriter) *edgeRecorder {
	return &edgeRecorder{ResponseWriterWrapper: &caddyhttp.ResponseWriterWrapper{ResponseWriter: w}}
}

func (e *edgeRecorder) note(code int) {
	if e.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		e.status, e.contentType = code, e.Header().Get("Content-Type")
	}
}

func (e *edgeRecorder) WriteHeader(code int) {
	e.note(code)
	e.ResponseWriterWrapper.WriteHeader(code)
}

func (e *edgeRecorder) Write(p []byte) (int, error) {
	e.note(http.StatusOK)
	return e.ResponseWriterWrapper.Write(p) //nolint:wrapcheck // a response writer must pass errors through
}

func (e *edgeRecorder) ReadFrom(src io.Reader) (int64, error) {
	e.note(http.StatusOK)
	return e.ResponseWriterWrapper.ReadFrom(src) //nolint:wrapcheck // a response writer must pass errors through
}

// served classifies the finished request sent; r carries what the handlers behind noted.
func (e *edgeRecorder) served(sent, r *http.Request, err error, why edgefw.Reason) edgefw.Served {
	status := e.status
	if status == 0 {
		status = http.StatusOK
		var herr caddyhttp.HandlerError
		if errors.As(err, &herr) && herr.StatusCode > 0 {
			status = herr.StatusCode
		} else if err != nil {
			status = http.StatusInternalServerError
		}
	}
	out := edgefw.Served{Status: status, Class: classOf(sent, e.contentType, status, why)}
	if c, ok := caddyhttp.GetVar(r.Context(), cacheOutcomeVar).(edgefw.CacheOutcome); ok {
		out.Cache = c
	}
	return out
}

// refused is the result of a request the firewall answered itself.
func refused(r *http.Request, why edgefw.Reason) edgefw.Served {
	return edgefw.Served{Status: http.StatusForbidden, Class: classOf(r, "", http.StatusForbidden, why)}
}

func classOf(r *http.Request, contentType string, status int, why edgefw.Reason) trafficclass.Class {
	bot := why == edgefw.ReasonBot || why == edgefw.ReasonAIBot || why == edgefw.ReasonShieldBot
	return trafficclass.Classify(r, trafficclass.Response{Status: status, ContentType: contentType, Shielded: bot}, trafficRulesFor(requestHost(r))).Class
}

// sentRequest copies the parts of r the classifier reads: a proxy strips and adds headers in place.
func sentRequest(r *http.Request) *http.Request {
	u := *r.URL
	h := make(http.Header, len(classHeaders))
	for _, k := range classHeaders {
		if v, ok := r.Header[k]; ok {
			h[k] = v
		}
	}
	return &http.Request{Method: r.Method, URL: &u, Host: r.Host, Header: h}
}

var classHeaders = []string{
	"User-Agent", "Accept", "Sec-Purpose", "Purpose", "X-Moz", "Next-Router-Prefetch", "Rsc", "Sec-Fetch-Dest", "X-Requested-With",
}

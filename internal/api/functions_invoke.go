package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/kit/netguard"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/kit/ids"
)

type functionCaptureStore interface {
	FunctionCaptureEnabled(ctx context.Context, name string) (bool, error)
	SetFunctionCapture(ctx context.Context, name string, enabled bool) error
}

type functionInputs struct {
	once  sync.Once
	store *functions.InputStore
	lim   functions.InvokeLimits

	obsMu    sync.Mutex
	obsOrder []string
	obs      map[string]invokeObservation
}

// invokeObservation is what a test call measured end to end, kept so the history can show the wake it waited through.
type invokeObservation struct {
	cold bool
	ms   float64
}

func (rt *Router) observeInvoke(fn, id string, cold bool, ms float64) {
	_, lim := rt.functionInputStore()
	fi := &rt.fnInputs
	fi.obsMu.Lock()
	defer fi.obsMu.Unlock()
	if fi.obs == nil {
		fi.obs = map[string]invokeObservation{}
	}
	id = fn + "/" + id
	fi.obs[id] = invokeObservation{cold: cold, ms: ms}
	fi.obsOrder = append(fi.obsOrder, id)
	for len(fi.obsOrder) > lim.InputEntries {
		delete(fi.obs, fi.obsOrder[0])
		fi.obsOrder = fi.obsOrder[1:]
	}
}

func (rt *Router) invokeObserved(fn, id string) (invokeObservation, bool) {
	fi := &rt.fnInputs
	fi.obsMu.Lock()
	defer fi.obsMu.Unlock()
	o, ok := fi.obs[fn+"/"+id]
	return o, ok
}

func (rt *Router) functionInputStore() (*functions.InputStore, functions.InvokeLimits) {
	rt.fnInputs.once.Do(func() {
		rt.fnInputs.lim = functions.InvokeLimitsFromEnv(nil)
		rt.fnInputs.store = functions.NewInputStore(rt.fnInputs.lim)
	})
	return rt.fnInputs.store, rt.fnInputs.lim
}

// FunctionInvokeRequest is one test call to a function through its public route.
type FunctionInvokeRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// FunctionInvokeResult is what the function answered, plus how the call went.
type FunctionInvokeResult struct {
	RequestID     string              `json:"request_id"`
	Status        int                 `json:"status"`
	Headers       map[string][]string `json:"headers"`
	Body          string              `json:"body"`
	BodyTruncated bool                `json:"body_truncated,omitempty"`
	DurationMs    float64             `json:"duration_ms"`
	ColdStart     bool                `json:"cold_start"`
	Stored        bool                `json:"input_stored"`
}

var invokeSkippedHeaders = map[string]bool{
	"host": true, "content-length": true, "connection": true, "x-request-id": true, "transfer-encoding": true,
}

// functionBaseURL resolves a function's public URL, or "" when name is not a function.
func (rt *Router) functionBaseURL(ctx context.Context, name string) (string, error) {
	sleep, err := rt.appSleep.GetAppSleep(ctx, name)
	if err != nil {
		return "", fmt.Errorf("load sleep settings: %w", err)
	}
	if !sleep.HoldRequests || sleep.IdleMinutes <= 0 {
		return "", nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return "", fmt.Errorf("load service: %w", err)
	}
	if len(svc.Domains) > 0 {
		return rt.publicHTTPSURL(ctx, svc.Domains[0]), nil
	}
	return rt.fallbackURLFor(ctx, *svc), nil
}

func (rt *Router) captureEnabled(ctx context.Context, name string) bool {
	cs, ok := rt.apps.(functionCaptureStore)
	if !ok {
		return false
	}
	on, err := cs.FunctionCaptureEnabled(ctx, name)
	if err != nil {
		rt.logger.Warn("api: read function capture failed", slog.String("function", name), slog.String("error", err.Error()))
		return false
	}
	return on
}

// functionRouteTransport always dials this host's own ingress (public host or loopback) on the URL's port,
// whatever the app domain resolves to.
func (rt *Router) functionRouteTransport() *http.Transport {
	dialer := &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("parse dial address %q: %w", address, err)
		}
		if ip := ap.Addr(); !netguard.IsPrivateTargetAllowed(ip) && ip.Unmap().String() != rt.publicHost {
			return fmt.Errorf("%w: %s", netguard.ErrBlockedAddress, ip)
		}
		return nil
	}}
	local := rt.publicHost
	if local == "" {
		local = "127.0.0.1"
	}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("split dial address %q: %w", address, err)
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(local, port))
		},
		TLSClientConfig:   rt.functionRouteTLS(local),
		DisableKeepAlives: true,
	}
}

// functionRouteTLS skips verification only over loopback, where the default self-signed certificate
// cannot be intercepted. Any other address must chain to a system, operator or internal CA root.
func (rt *Router) functionRouteTLS(local string) *tls.Config {
	if ip, err := netip.ParseAddr(local); local == "localhost" || err == nil && ip.Unmap().IsLoopback() {
		return &tls.Config{InsecureSkipVerify: true} //nolint:gosec // loopback to the platform's own ingress
	}
	roots := netguard.DefaultTrust.Roots()
	if roots != nil {
		roots = roots.Clone()
	} else if sys, err := x509.SystemCertPool(); err == nil {
		roots = sys
	} else {
		roots = x509.NewCertPool()
	}
	if ca, err := rt.readInternalCA(context.Background()); err == nil {
		roots.AppendCertsFromPEM([]byte(ca.PEM))
	}
	return &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
}

// runFunctionInvoke sends the request to the function's real route, following the wake redirect.
func (rt *Router) runFunctionInvoke(ctx context.Context, name, base string, in FunctionInvokeRequest) (FunctionInvokeResult, error) {
	inputs, lim := rt.functionInputStore()
	method := strings.ToUpper(strings.TrimSpace(in.Method))
	if method == "" {
		method = http.MethodGet
	}
	path := in.Path
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if len(in.Body) > lim.RequestBytes {
		return FunctionInvokeResult{}, fmt.Errorf("body is larger than %d bytes", lim.RequestBytes)
	}
	target := base + path
	if _, err := url.ParseRequestURI(target); err != nil {
		return FunctionInvokeResult{}, fmt.Errorf("invalid path: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader([]byte(in.Body))) //nolint:gosec // G704: the operator calls their own function route on purpose
	if err != nil {
		return FunctionInvokeResult{}, fmt.Errorf("build request: %w", err)
	}
	sent := http.Header{}
	for k, v := range in.Headers {
		if invokeSkippedHeaders[strings.ToLower(k)] {
			continue
		}
		req.Header.Set(k, v)
		sent.Set(k, v)
	}
	id := ids.MustHex(8)
	req.Header.Set("X-Request-Id", id)

	cold := false
	client := &http.Client{
		Timeout:   lim.Timeout,
		Transport: rt.functionRouteTransport(),
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) > 1 || next.URL.String() != target {
				return http.ErrUseLastResponse
			}
			cold = true
			return nil
		},
	}
	start := time.Now()
	resp, err := client.Do(req) //nolint:gosec // G704: the operator calls their own function route on purpose
	if err != nil {
		return FunctionInvokeResult{}, fmt.Errorf("call function: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(lim.ResponseBytes)+1))
	if err != nil {
		return FunctionInvokeResult{}, fmt.Errorf("read response: %w", err)
	}
	elapsed := time.Since(start)
	res := FunctionInvokeResult{
		RequestID: id, Status: resp.StatusCode, Headers: resp.Header, DurationMs: float64(elapsed) / float64(time.Millisecond), ColdStart: cold,
	}
	if len(raw) > lim.ResponseBytes {
		raw, res.BodyTruncated = raw[:lim.ResponseBytes], true
	}
	res.Body = strings.ToValidUTF8(string(raw), "�")
	rt.observeInvoke(name, id, cold, res.DurationMs)
	if rt.captureEnabled(ctx, name) {
		inputs.Put(id, functions.Input{Function: name, Method: method, Path: path, Headers: sent, Body: in.Body, At: start})
		res.Stored = true
	}
	return res, nil
}

func (rt *Router) invokeTarget(w http.ResponseWriter, r *http.Request) (name, base string, ok bool) {
	name = r.PathValue("name")
	base, err := rt.functionBaseURL(r.Context(), name)
	switch {
	case err != nil:
		rt.internalError(w, "api: invoke function: resolve url failed", err, slog.String("function", name))
	case base == "":
		writeError(w, http.StatusNotFound, "function not found or it has no URL yet")
	default:
		return name, base, true
	}
	return "", "", false
}

// handleInvokeFunction handles POST /api/v1/functions/{name}/invoke: a test call through the real route, wake included.
func (rt *Router) handleInvokeFunction(w http.ResponseWriter, r *http.Request) {
	name, base, ok := rt.invokeTarget(w, r)
	if !ok {
		return
	}
	in, ok := decodeJSON[FunctionInvokeRequest](w, r, 1<<20, decodeMessage("body must be a JSON invoke request"))
	if !ok {
		return
	}
	rt.respondInvoke(w, r, name, base, in)
}

// handleReplayFunctionInvocation handles POST /api/v1/functions/{name}/invocations/{id}/replay.
func (rt *Router) handleReplayFunctionInvocation(w http.ResponseWriter, r *http.Request) {
	name, base, ok := rt.invokeTarget(w, r)
	if !ok {
		return
	}
	inputs, _ := rt.functionInputStore()
	stored, found := inputs.Get(r.PathValue("id"))
	if !found || stored.Function != name {
		writeError(w, http.StatusNotFound, "no stored input for this invocation")
		return
	}
	headers := map[string]string{}
	for k, v := range stored.Headers {
		if len(v) > 0 {
			headers[k] = v[0]
		}
	}
	rt.respondInvoke(w, r, name, base, FunctionInvokeRequest{Method: stored.Method, Path: stored.Path, Headers: headers, Body: stored.Body})
}

func (rt *Router) respondInvoke(w http.ResponseWriter, r *http.Request, name, base string, in FunctionInvokeRequest) {
	res, err := rt.runFunctionInvoke(r.Context(), name, base, in)
	if err != nil {
		rt.logger.Warn("api: invoke function failed", slog.String("function", name), slog.String("error", err.Error()))
		var ue *url.Error
		if errors.As(err, &ue) {
			writeError(w, http.StatusBadGateway, "the function did not answer: "+ue.Err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}

type functionCaptureBody struct {
	Enabled bool `json:"enabled"`
}

// handleGetFunctionCapture handles GET /api/v1/functions/{name}/capture.
func (rt *Router) handleGetFunctionCapture(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, functionCaptureBody{Enabled: rt.captureEnabled(r.Context(), r.PathValue("name"))})
}

// handleSetFunctionCapture handles PUT /api/v1/functions/{name}/capture: opt a function in or out of replay storage.
func (rt *Router) handleSetFunctionCapture(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	cs, ok := rt.apps.(functionCaptureStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "input capture is not available")
		return
	}
	body, ok := decodeJSON[functionCaptureBody](w, r, 1<<10, decodeMessage("body must be {\"enabled\": true|false}"))
	if !ok {
		return
	}
	if err := cs.SetFunctionCapture(r.Context(), name, body.Enabled); err != nil {
		rt.internalError(w, "api: set function capture failed", err, slog.String("function", name))
		return
	}
	if !body.Enabled {
		inputs, _ := rt.functionInputStore()
		inputs.Forget(name)
	}
	writeJSON(w, http.StatusOK, body)
}

// FunctionInvocation is one recorded call at the edge.
type FunctionInvocation struct {
	ID         string    `json:"id"`
	Time       time.Time `json:"time"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	Status     int       `json:"status"`
	DurationMs float64   `json:"duration_ms"`
	ColdStart  bool      `json:"cold_start"`
	BytesIn    int64     `json:"bytes_in"`
	BytesOut   int64     `json:"bytes_out"`
	TraceID    string    `json:"trace_id,omitempty"`
	Replayable bool      `json:"replayable"`
	LogsFrom   time.Time `json:"logs_from"`
	LogsTo     time.Time `json:"logs_to"`
}

// mergeColdRecords folds the wake hook's held 307 into the replayed call that shares its request id.
// A 307 whose replay carries another id is paired by client, method and path when the replay starts within the hold.
func mergeColdRecords(recs []ingress.AccessRecord) []ingress.AccessRecord {
	cold := map[string]ingress.AccessRecord{}
	for _, rec := range recs {
		if rec.Cold && rec.RequestID != "" {
			cold[rec.RequestID] = rec
		}
	}
	// Ids of 307 rows that found no same-id replay; each may claim one later call.
	loose := map[string]bool{}
	for id := range cold {
		loose[id] = true
	}
	for _, rec := range recs {
		if !rec.Cold {
			delete(loose, rec.RequestID)
		}
	}
	claimed := map[int]ingress.AccessRecord{}
	dropped := map[string]bool{}
	for id := range loose {
		c := cold[id]
		if !c.Client.IsValid() {
			continue
		}
		best, bestAt := -1, time.Time{}
		for i, rec := range recs {
			if rec.Cold || rec.Client != c.Client || rec.Host != c.Host || rec.Method != c.Method || rec.Path != c.Path {
				continue
			}
			// A replay with its own same-id hold is already paired.
			if _, own := cold[rec.RequestID]; own {
				continue
			}
			if _, taken := claimed[i]; taken || rec.Time.Before(c.Time) || rec.Time.After(c.Time.Add(coldPairSpan(c))) {
				continue
			}
			if best < 0 || rec.Time.Before(bestAt) {
				best, bestAt = i, rec.Time
			}
		}
		if best >= 0 {
			claimed[best] = c
			dropped[id] = true
		}
	}
	out := make([]ingress.AccessRecord, 0, len(recs))
	for i, rec := range recs {
		if c, ok := claimed[i]; ok {
			rec.Cold, rec.Time, rec.Millis = true, c.Time, rec.Millis+c.Millis
		} else if c, ok := cold[rec.RequestID]; ok {
			if rec.Cold {
				// A 307 nobody replayed stays visible as its own cold call.
				if dropped[rec.RequestID] || !loose[rec.RequestID] {
					continue
				}
			} else {
				rec.Cold, rec.Time, rec.Millis = true, c.Time, rec.Millis+c.Millis
			}
		}
		out = append(out, rec)
	}
	return out
}

// coldPairSpan is how long after a held 307 its replay can still start: the hold plus the ingress settle.
func coldPairSpan(c ingress.AccessRecord) time.Duration {
	return time.Duration(c.Millis*float64(time.Millisecond)) + wakeIngressSettle
}

// handleListFunctionInvocations handles GET /api/v1/functions/{name}/invocations: recent edge calls, newest first.
func (rt *Router) handleListFunctionInvocations(w http.ResponseWriter, r *http.Request) {
	if rt.access == nil {
		writeError(w, http.StatusNotImplemented, "edge access log is not configured on this control plane")
		return
	}
	name := r.PathValue("name")
	var f ingress.AccessFilter
	var err error
	if f.Since, err = parseOptionalTime(r.URL.Query().Get("since")); err != nil {
		writeError(w, http.StatusBadRequest, "since must be RFC3339")
		return
	}
	f.Limit = invocationLimit(r.URL.Query().Get("limit"))
	inputs, lim := rt.functionInputStore()
	recs := mergeColdRecords(rt.access.AppAccess(name, f))
	out := make([]FunctionInvocation, 0, len(recs))
	for _, rec := range recs {
		_, stored := inputs.Get(rec.RequestID)
		if o, seen := rt.invokeObserved(name, rec.RequestID); seen {
			rec.Cold = rec.Cold || o.cold
			rec.Millis = max(rec.Millis, o.ms)
		}
		dur := time.Duration(rec.Millis * float64(time.Millisecond))
		out = append(out, FunctionInvocation{
			ID: rec.RequestID, Time: rec.Time, Method: rec.Method, Path: rec.Path, Status: rec.Status, DurationMs: rec.Millis,
			ColdStart: rec.Cold, BytesIn: rec.BytesIn, BytesOut: rec.BytesOut, TraceID: rec.TraceID, Replayable: stored,
			LogsFrom: rec.Time.Add(-lim.LogPad), LogsTo: rec.Time.Add(dur + lim.LogPad),
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"invocations": out, "capture": rt.captureEnabled(r.Context(), name)})
}

func invocationLimit(v string) int {
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n < 1 {
		return 0
	}
	return n
}

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/fielddesc"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// logDrainResource is GET/PUT /api/v1/apps/{name}/log-drain's response
// body: the app name plus store.LogDrain's own fields, the same
// "deliberately its own small type, not a reuse of appResource" shape
// appStorageResource already establishes for the equivalent storage
// route.
type logDrainResource struct {
	AppName string             `json:"app_name"`
	Type    store.LogDrainType `json:"type"`
	Target  string             `json:"target"`
	Enabled bool               `json:"enabled"`
	// HeaderName is returned; the value never is, only whether one is stored.
	HeaderName string `json:"header_name,omitempty"`
	HeaderSet  bool   `json:"header_set,omitempty"`
	// Index is the Splunk index; TokenSet says a HEC token is stored, the token is never returned.
	Index    string `json:"index,omitempty"`
	TokenSet bool   `json:"token_set,omitempty"`
	// Username is the basic auth user of an elasticsearch drain; empty means an API key is stored.
	Username string `json:"username,omitempty"`
	// Delivery is set on reads of an enabled drain.
	Delivery *logDrainDelivery `json:"delivery,omitempty"`
}

// setLogDrainRequest is handleSetAppLogDrain's request body.
type setLogDrainRequest struct {
	Type    store.LogDrainType `json:"type"`
	Target  string             `json:"target"`
	Enabled bool               `json:"enabled"`
	// HeaderName empty clears the header. HeaderValue is write only: empty keeps the stored value.
	HeaderName  string `json:"header_name,omitempty"`
	HeaderValue string `json:"header_value,omitempty"`
	// Token is the write only Splunk HEC token; empty keeps the stored one.
	Token string `json:"token,omitempty"`
	Index string `json:"index,omitempty"`
	// Username switches an elasticsearch drain to basic auth, with Token as the password.
	Username string `json:"username,omitempty"`
	// ExpectedType and ExpectedTarget are what the caller was shown; a stored drain that differs refuses the write.
	ExpectedType   store.LogDrainType `json:"expected_type,omitempty"`
	ExpectedTarget string             `json:"expected_target,omitempty"`
}

const logDrainChangedMessage = "the log drain changed since it was read, reload and try again"

// logDrainWrites makes the expectation check, credential write and row update one step, so a refused write stores nothing.
var logDrainWrites sync.Mutex

type logDrainSwapper interface {
	SwapServiceLogDrain(ctx context.Context, name string, prev, next *store.LogDrain) error
}

var _ logDrainSwapper = (*store.DB)(nil)

// saveLogDrain writes next only while the stored drain is still prev.
func (rt *Router) saveLogDrain(ctx context.Context, name string, prev, next *store.LogDrain) error {
	if s, ok := rt.apps.(logDrainSwapper); ok {
		return s.SwapServiceLogDrain(ctx, name, prev, next)
	}
	return rt.apps.UpdateServiceLogDrain(ctx, name, next)
}

// logDrainAsExpected compares against the target as this caller sees it, which may be redacted.
func (rt *Router) logDrainAsExpected(r *http.Request, req setLogDrainRequest, d *store.LogDrain) bool {
	if req.ExpectedType == "" && req.ExpectedTarget == "" {
		return true
	}
	if d == nil || (req.ExpectedType != "" && req.ExpectedType != d.Type) {
		return false
	}
	return req.ExpectedTarget == "" || req.ExpectedTarget == rt.notifyTargetFor(r, "", d.Target)
}

// usesDrainToken is true for the sinks whose credential is the write only token.
func usesDrainToken(t store.LogDrainType) bool {
	return t == store.LogDrainSplunk || t == store.LogDrainElasticsearch
}

func toLogDrainResource(name string, d store.LogDrain) logDrainResource {
	return logDrainResource{AppName: name, Type: d.Type, Target: d.Target, Enabled: d.Enabled, HeaderName: d.HeaderName, HeaderSet: d.HeaderName != "", Index: d.Index, TokenSet: usesDrainToken(d.Type), Username: d.Username}
}

func decodeSetLogDrain(body io.Reader) (setLogDrainRequest, map[string]json.RawMessage, error) {
	var req setLogDrainRequest
	var sent map[string]json.RawMessage
	raw, err := io.ReadAll(body)
	if err != nil {
		return req, nil, err
	}
	if err := json.Unmarshal(raw, &sent); err != nil {
		return req, nil, err
	}
	err = json.Unmarshal(raw, &req)
	return req, sent, err
}

// mergeLogDrain keeps the stored value of every field the body leaves out; a new drain starts enabled.
func mergeLogDrain(req *setLogDrainRequest, sent map[string]json.RawMessage, prev *store.LogDrain) {
	has := func(k string) bool { _, ok := sent[k]; return ok }
	if prev == nil {
		req.Enabled = req.Enabled || !has("enabled")
		return
	}
	if !has("type") {
		req.Type = prev.Type
	}
	if !has("target") {
		req.Target = prev.Target
	}
	if !has("enabled") {
		req.Enabled = prev.Enabled
	}
	if !has("index") && usesDrainToken(req.Type) {
		req.Index = prev.Index
	}
	if !has("username") && req.Type == store.LogDrainElasticsearch {
		req.Username = prev.Username
	}
	if !has("header_name") && req.Type == store.LogDrainHTTP {
		req.HeaderName = prev.HeaderName
	}
}

// validLogDrainHeaderName accepts an HTTP token and refuses names that would break framing.
func validLogDrainHeaderName(name string) bool {
	if name == "" || len(name) > 100 {
		return false
	}
	for _, c := range name {
		ok := c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !ok {
			return false
		}
	}
	switch strings.ToLower(name) {
	case "host", "content-length", "content-type", "transfer-encoding", "connection":
		return false
	}
	return true
}

// handleGetAppLogDrain handles GET /api/v1/apps/{name}/log-drain: the
// app's currently configured external log-forwarding sink, 404 if the
// app doesn't exist or has none configured (a caller can't tell those
// two 404 cases apart from status code alone today, the same shape
// handleGetApp's own 404 already has for a missing app).
func (rt *Router) handleGetAppLogDrain(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: get app log drain failed", err, slog.String("name", name))
		return
	}
	if svc.LogDrain == nil {
		writeError(w, http.StatusNotFound, "no log drain configured for this app")
		return
	}

	res := toLogDrainResource(name, *svc.LogDrain)
	res.Target = rt.notifyTargetFor(r, "", res.Target)
	res.Delivery = rt.logDrainDelivery(name, *svc.LogDrain)
	writeJSON(w, http.StatusOK, res)
}

// handleSetAppLogDrain handles PUT /api/v1/apps/{name}/log-drain:
// forwards this app's container log stream to an external HTTP endpoint
// or syslog target, in addition to (never instead of) the existing
// node-local store (internal/telemetry.DrainForwarder taps
// LogBroadcaster the same way a live SSE viewer does, see that
// package's own doc comment).
func (rt *Router) handleSetAppLogDrain(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	req, sent, err := decodeSetLogDrain(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	logDrainWrites.Lock()
	defer logDrainWrites.Unlock()

	// Check the app first so no secret is written for a name that does not exist.
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set app log drain failed", err, slog.String("name", name))
		return
	}
	if !rt.logDrainAsExpected(r, req, svc.LogDrain) {
		writeError(w, http.StatusConflict, logDrainChangedMessage)
		return
	}
	if r.URL.Query().Get(queryKeepUnset) == "true" {
		mergeLogDrain(&req, sent, svc.LogDrain)
	}
	if res, ok := fielddesc.Get(fielddesc.LogDrain); ok {
		if msg := fielddesc.FirstProblem(res.Validate(map[string]string{"type": string(req.Type), "target": req.Target})); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}

	drain := store.LogDrain{Type: req.Type, Target: req.Target, Enabled: req.Enabled}
	if usesDrainToken(req.Type) {
		if !rt.applyLogDrainToken(w, r, name, &drain, req, svc.LogDrain) {
			return
		}
	} else if req.Token != "" {
		writeError(w, http.StatusBadRequest, "token is only used by a splunk, elasticsearch or opensearch drain")
		return
	} else if !rt.applyLogDrainHeader(w, r, name, &drain, req, svc.LogDrain) {
		return
	}
	if err := rt.saveLogDrain(r.Context(), name, svc.LogDrain, &drain); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if errors.Is(err, store.ErrLogDrainChanged) {
		writeError(w, http.StatusConflict, logDrainChangedMessage)
		return
	} else if err != nil {
		rt.internalError(w, "api: set app log drain failed", err, slog.String("name", name))
		return
	}

	writeJSON(w, http.StatusOK, toLogDrainResource(name, drain))
}

// applyLogDrainHeader stores or clears the optional auth header and reports whether the request may go on.
// The value goes only to the secrets store; a blank value keeps what is stored.
func (rt *Router) applyLogDrainHeader(w http.ResponseWriter, r *http.Request, name string, drain *store.LogDrain, req setLogDrainRequest, prev *store.LogDrain) bool {
	ns := store.LogDrainSecretService(name)
	if req.HeaderName == "" || req.Type != store.LogDrainHTTP {
		if req.HeaderValue != "" {
			writeError(w, http.StatusBadRequest, "header_value needs header_name on an http drain")
			return false
		}
		if rt.secrets != nil {
			if err := rt.secrets.DeleteAll(r.Context(), ns); err != nil {
				rt.internalError(w, "api: clear log drain header failed", err, slog.String("name", name))
				return false
			}
		}
		return true
	}
	if !validLogDrainHeaderName(req.HeaderName) {
		writeError(w, http.StatusBadRequest, "header_name must be a plain header name such as Authorization")
		return false
	}
	if strings.ContainsAny(req.HeaderValue, "\r\n") {
		writeError(w, http.StatusBadRequest, "header_value must be a single line")
		return false
	}
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured, set the master key to store a drain header")
		return false
	}
	if req.HeaderValue == "" {
		have, err := rt.secrets.Exists(r.Context(), ns, store.LogDrainSecretKey)
		if err != nil {
			rt.internalError(w, "api: check log drain header failed", err, slog.String("name", name))
			return false
		}
		if !have {
			writeError(w, http.StatusBadRequest, "header_value is required with a new header_name")
			return false
		}
		// A stored value must never follow a changed destination.
		if prev == nil || prev.Type != req.Type || prev.Target != req.Target {
			writeError(w, http.StatusBadRequest, "header_value is required when the target changes")
			return false
		}
	} else if err := rt.secrets.SetValueGuarded(r.Context(), ns, store.LogDrainSecretKey, req.HeaderValue, true); err != nil {
		rt.internalError(w, "api: store log drain header failed", err, slog.String("name", name))
		return false
	}
	drain.HeaderName = req.HeaderName
	return true
}

// applyLogDrainToken stores the Splunk HEC token in the secrets store and reports whether the request may go on.
// A blank token keeps the stored one only while the destination is unchanged.
func (rt *Router) applyLogDrainToken(w http.ResponseWriter, r *http.Request, name string, drain *store.LogDrain, req setLogDrainRequest, prev *store.LogDrain) bool {
	ns := store.LogDrainSecretService(name)
	if req.Type == store.LogDrainElasticsearch {
		if msg := checkElasticsearchDrain(req); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return false
		}
		drain.Username = req.Username
	} else if req.Username != "" {
		writeError(w, http.StatusBadRequest, "username is only used by an elasticsearch drain")
		return false
	}
	if strings.ContainsAny(req.Token, "\r\n") {
		writeError(w, http.StatusBadRequest, "token must be a single line")
		return false
	}
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured, set the master key to store a drain token")
		return false
	}
	if req.Token == "" {
		have, err := rt.secrets.Exists(r.Context(), ns, store.LogDrainSecretKey)
		if err != nil {
			rt.internalError(w, "api: check log drain token failed", err, slog.String("name", name))
			return false
		}
		if !have || prev == nil || prev.Type != req.Type || prev.Target != req.Target || prev.Username != drain.Username {
			writeError(w, http.StatusBadRequest, "token is required for a new drain or when its target or username changes")
			return false
		}
	} else if err := rt.secrets.SetValueGuarded(r.Context(), ns, store.LogDrainSecretKey, req.Token, true); err != nil {
		rt.internalError(w, "api: store log drain token failed", err, slog.String("name", name))
		return false
	}
	drain.Index = strings.TrimSpace(req.Index)
	return true
}

// checkElasticsearchDrain vets the index name and the basic auth user, the two free text fields of that sink.
func checkElasticsearchDrain(req setLogDrainRequest) string {
	if idx := strings.TrimSpace(req.Index); idx != "" && !telemetry.ValidElasticIndex(idx) {
		return "index must be a lowercase index or data stream name, optionally with " + telemetry.ElasticDateToken + " for the day"
	}
	if strings.ContainsAny(req.Username, ":\r\n") {
		return "username must be a single line without a colon"
	}
	return ""
}

// handleClearAppLogDrain handles DELETE /api/v1/apps/{name}/log-drain:
// stops forwarding this app's logs externally, leaving the node-local
// store and live tail untouched.
func (rt *Router) handleClearAppLogDrain(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	logDrainWrites.Lock()
	defer logDrainWrites.Unlock()

	if rt.secrets != nil {
		if err := rt.secrets.DeleteAll(r.Context(), store.LogDrainSecretService(name)); err != nil {
			rt.internalError(w, "api: clear log drain header failed", err, slog.String("name", name))
			return
		}
	}
	if err := rt.apps.UpdateServiceLogDrain(r.Context(), name, nil); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: clear app log drain failed", err, slog.String("name", name))
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleGetLogDrainFields handles GET /api/v1/log-drains/field-descriptors: the field registry the CLI,
// the dashboard card and the docs are built from.
func (rt *Router) handleGetLogDrainFields(w http.ResponseWriter, _ *http.Request) {
	res, ok := fielddesc.Get(fielddesc.LogDrain)
	if !ok {
		rt.internalError(w, "field descriptors", errors.New("field descriptors unavailable"))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

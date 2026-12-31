package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/ofrep"
	"github.com/glincker/levelrail/internal/store"
)

// handleOFREPEvaluate evaluates one flag for OpenFeature SDKs (OFREP), with the
// same evaluator as the flags evaluate route. A flag of an app the caller cannot read is "not found".
func (rt *Router) handleOFREPEvaluate(w http.ResponseWriter, r *http.Request) {
	// ref: 4bcf578bcae6
	key := r.PathValue("key")
	w.Header().Set("Cache-Control", "no-store")
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, ofrep.MaxBodyBytes))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, ofrep.Failure{Key: key, ErrorCode: ofrep.CodeParseError, ErrorDetails: "the body could not be read or is too large"})
		return
	}
	ec, code, err := ofrep.ParseContext(body)
	if code != "" {
		writeJSON(w, http.StatusBadRequest, ofrep.Failure{Key: key, ErrorCode: code, ErrorDetails: err.Error()})
		return
	}
	notFound := ofrep.Failure{Key: key, ErrorCode: ofrep.CodeFlagNotFound}
	f, err := rt.featureFlags.GetFeatureFlagByKey(r.Context(), key)
	if errors.Is(err, store.ErrFeatureFlagNotFound) {
		writeJSON(w, http.StatusNotFound, notFound)
		return
	}
	if err != nil {
		rt.internalError(w, "api: ofrep evaluate failed", err, slog.String("key", key))
		return
	}
	denied, err := rt.firstDeniedRef(r, AbilityRead, []resourceRef{appRef(f.ServiceName)})
	if err != nil {
		rt.internalError(w, "api: ofrep evaluate: access check failed", err, slog.String("key", key))
		return
	}
	if denied != nil {
		writeJSON(w, http.StatusNotFound, notFound)
		return
	}
	on := evaluateTargetedFeatureFlag(f, ec.Environment, ec.TargetingKey, ec.Attributes)
	writeJSON(w, http.StatusOK, ofrep.Result(f.Key, ofrepReason(f, ec), on))
}

// handleOFREPEvaluateAll evaluates every flag at once, as client side OpenFeature providers
// load them. Flags of apps the caller cannot read are left out.
func (rt *Router) handleOFREPEvaluateAll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, ofrep.MaxBodyBytes))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, ofrep.BulkFailure{ErrorCode: ofrep.CodeParseError, ErrorDetails: "the body could not be read or is too large"})
		return
	}
	ec, code, err := ofrep.ParseContext(body)
	if code != "" {
		writeJSON(w, http.StatusBadRequest, ofrep.BulkFailure{ErrorCode: code, ErrorDetails: err.Error()})
		return
	}
	flags, err := rt.readableFeatureFlags(r)
	if err != nil {
		rt.internalError(w, "api: ofrep bulk evaluate failed", err)
		return
	}
	out := ofrep.Bulk{Flags: make([]ofrep.Success, 0, len(flags))}
	for _, f := range flags {
		on := evaluateTargetedFeatureFlag(f, ec.Environment, ec.TargetingKey, ec.Attributes)
		out.Flags = append(out.Flags, ofrep.Result(f.Key, ofrepReason(f, ec), on))
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		rt.internalError(w, "api: ofrep bulk encode failed", err)
		return
	}
	etag := ofrep.ETag(encoded)
	w.Header().Set("ETag", etag)
	if ofrep.Matches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// readableFeatureFlags lists the flags of every app the caller can read, sorted by key.
func (rt *Router) readableFeatureFlags(r *http.Request) ([]store.FeatureFlag, error) {
	apps, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		return nil, err
	}
	caller, err := rt.newRefCaller(r)
	if err != nil {
		return nil, err
	}
	flagsOf, err := rt.featureFlagsByApp(r.Context())
	if err != nil {
		return nil, err
	}
	var out []store.FeatureFlag
	for _, a := range apps {
		flags, err := flagsOf(a.Name)
		if err != nil {
			return nil, err
		}
		if len(flags) == 0 {
			continue
		}
		denied, err := rt.firstDeniedRefFor(r.Context(), caller, AbilityRead, []resourceRef{appRef(a.Name)})
		if err != nil {
			return nil, err
		}
		if denied != nil {
			continue
		}
		out = append(out, flags...)
	}
	slices.SortFunc(out, func(a, b store.FeatureFlag) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

// ofrepReason says why the evaluator answered as it did.
func ofrepReason(f store.FeatureFlag, ec ofrep.Context) string {
	enabled := f.Enabled
	if on, ok := f.Environments[ec.Environment]; ok {
		enabled = on
	}
	if !enabled {
		return ofrep.ReasonDisabled
	}
	// With no rollout share left, only a matching rule can turn the flag on.
	rulesOnly := f
	rulesOnly.RolloutPercentage = 0
	switch {
	case evaluateTargetedFeatureFlag(rulesOnly, ec.Environment, ec.TargetingKey, ec.Attributes):
		return ofrep.ReasonTargetingMatch
	case f.RolloutPercentage > 0 && f.RolloutPercentage < 100:
		return ofrep.ReasonSplit
	}
	return ofrep.ReasonStatic
}

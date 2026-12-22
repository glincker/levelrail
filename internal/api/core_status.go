package api

import (
	"net/http"
	"sort"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/core"
)

// CoreStatusSource reports the configured mode and the engine supervisor snapshot.
type CoreStatusSource func() (core.Mode, core.Status)

var coreStatusSource atomic.Pointer[CoreStatusSource]

// SetCoreStatusSource installs the supervisor view; nil restores the built-in only answer.
func SetCoreStatusSource(src CoreStatusSource) {
	// ref: c08c80d92cd8
	if src == nil {
		coreStatusSource.Store(nil)
		return
	}
	coreStatusSource.Store(&src)
}

var coreDeliveryNote atomic.Pointer[func() string]

// SetCoreDeliveryNote installs the reader of the last engine delivery failure; nil clears it.
func SetCoreDeliveryNote(note func() string) {
	if note == nil {
		coreDeliveryNote.Store(nil)
		return
	}
	coreDeliveryNote.Store(&note)
}

// Engine states shown to operators. Frozen only applies once remote nodes exist.
const (
	engineBuiltin      = "builtin"
	engineStarting     = "starting"
	engineActive       = "active"
	engineFrozen       = "frozen"
	engineIncompatible = "incompatible"
	engineUnverified   = "verification_failed"
)

type coreStatusResource struct {
	Mode            string `json:"mode"`
	Engine          string `json:"engine"`
	EngineVersion   string `json:"engine_version,omitempty"`
	ProtocolVersion int    `json:"protocol_version"`
	LastError       string `json:"last_error,omitempty"`
	MultiNode       bool   `json:"multi_node"`
	// Additive: why the engine for this release could not be delivered.
	DeliveryError string `json:"delivery_error,omitempty"`
	// Additive: protocol minor, advertised services and in-memory decision counters.
	ProtocolMinor int32                 `json:"protocol_minor"`
	Services      []coreServiceResource `json:"services"`
	// Additive: configured features ignored while no engine is active.
	Warnings []string `json:"warnings,omitempty"`
	// Additive: the link role, a separate process that is off by default.
	Link coreLinkResource `json:"link"`
}

// coreLinkResource says whether servers can be linked and, when not, why.
type coreLinkResource struct {
	State            string `json:"state"`
	Enabled          bool   `json:"enabled"`
	Available        bool   `json:"available"`
	EngineVersion    string `json:"engine_version,omitempty"`
	MinEngineVersion string `json:"min_engine_version"`
	Restarts         int    `json:"restarts"`
}

func linkResource(st core.LinkRoleStatus) coreLinkResource {
	return coreLinkResource{
		State: string(st.State), Enabled: st.Enabled, Available: st.Available(),
		EngineVersion: st.EngineVersion, MinEngineVersion: st.MinVersion, Restarts: st.Restarts,
	}
}

type coreServiceResource struct {
	Name           string `json:"name"`
	ServedByEngine uint64 `json:"served_by_engine"`
	FellBack       uint64 `json:"fell_back"`
	Refused        uint64 `json:"refused"`
	LastDecisionAt string `json:"last_decision_at,omitempty"`
}

// handleCoreStatus handles GET /api/v1/system/core: which decision engine is in charge, read-only.
func (rt *Router) handleCoreStatus(w http.ResponseWriter, r *http.Request) {
	res := coreStatusResource{Mode: string(core.ModeAuto), Engine: engineBuiltin, ProtocolVersion: core.ProtocolMajor, ProtocolMinor: core.ProtocolMinor, Services: []coreServiceResource{}}
	if rt.nodes != nil {
		if ns, err := rt.nodes.ListNodes(r.Context()); err == nil {
			res.MultiNode = len(ns) > 0
		}
	}
	if p := coreStatusSource.Load(); p != nil {
		mode, st := (*p)()
		applyCoreStatus(&res, mode, st)
	}
	if p := coreDeliveryNote.Load(); p != nil && res.Mode != string(core.ModeOff) {
		res.DeliveryError = (*p)()
	}
	res.Warnings = rt.EngineFeatureWarnings(r.Context())
	res.Link = linkResource(core.LinkRole().Status())
	writeJSON(w, http.StatusOK, res)
}

func applyCoreStatus(res *coreStatusResource, mode core.Mode, st core.Status) {
	if mode != "" {
		res.Mode = string(mode)
	}
	switch st.State {
	case core.StateStarting:
		res.Engine = engineStarting
	case core.StateReady:
		res.Engine = engineActive
	case core.StateRestarting:
		res.LastError = "unavailable"
		if res.MultiNode {
			res.Engine = engineFrozen
		}
	case core.StateUnverified:
		res.Engine, res.LastError = engineUnverified, "verification"
	case core.StateIncompatible, core.StateUnsupported:
		res.Engine, res.LastError = engineIncompatible, "incompatible"
	}
	if st.State != core.StateDisabled && st.State != core.StateAbsent {
		res.EngineVersion = st.EngineVersion
	}
	if st.State == core.StateReady {
		res.ProtocolMinor = st.ProtocolMinor
	}
	// Counters stay visible after a failed check so fell_back is never hidden.
	res.Services = serviceResources(st, st.State == core.StateReady)
}

func serviceResources(st core.Status, advertised bool) []coreServiceResource {
	out := make([]coreServiceResource, 0, len(st.Usage))
	names := st.Services
	if !advertised {
		names = names[:0:0]
		for n := range st.Usage {
			names = append(names, n)
		}
		sort.Strings(names)
	}
	for _, name := range names {
		u := st.Usage[name]
		r := coreServiceResource{Name: name, ServedByEngine: u.ServedByEngine, FellBack: u.FellBack, Refused: u.Refused}
		if !u.LastDecisionAt.IsZero() {
			r.LastDecisionAt = u.LastDecisionAt.Format(time.RFC3339)
		}
		out = append(out, r)
	}
	return out
}

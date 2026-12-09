package api

import (
	"net/http"
	"sync/atomic"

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
}

// handleCoreStatus handles GET /api/v1/system/core: which decision engine is in charge, read-only.
func (rt *Router) handleCoreStatus(w http.ResponseWriter, r *http.Request) {
	res := coreStatusResource{Mode: string(core.ModeAuto), Engine: engineBuiltin, ProtocolVersion: core.ProtocolMajor}
	if rt.nodes != nil {
		if ns, err := rt.nodes.ListNodes(r.Context()); err == nil {
			res.MultiNode = len(ns) > 0
		}
	}
	if p := coreStatusSource.Load(); p != nil {
		mode, st := (*p)()
		applyCoreStatus(&res, mode, st)
	}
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
}

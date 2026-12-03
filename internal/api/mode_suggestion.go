package api

import (
	"net/http"
	"os"
	"runtime"

	"github.com/glincker/levelrail/internal/desktopmode"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/modedetect"
	"github.com/glincker/levelrail/internal/vmruntime/guest"
)

// Local sources of the mode facts; tests replace them.
var (
	managedMarkerPath = guest.ManagedMarkerPath
	modeInterfaces    = modedetect.HostInterfaces
	modeReadFile      = os.ReadFile
)

type modeSuggestionResource struct {
	// Mode is null when there is not enough to preselect one.
	Mode       *string `json:"mode"`
	Confidence string  `json:"confidence"`
	ReasonCode string  `json:"reason_code"`
	Reason     string  `json:"reason"`
}

// managedVM reports whether this control plane runs in the managed VM, and the host's model family.
func managedVM() (bool, string) {
	// ref: 49d39c48c07c
	if !localmode.Enabled(os.Getenv) {
		return false, ""
	}
	if raw, err := modeReadFile(managedMarkerPath); err == nil {
		return true, guest.ParseManagedMarker(raw)
	}
	// A VM provisioned before the marker existed still runs in desktop mode, which only the VM sets.
	on, err := desktopmode.Mode(os.Getenv)
	return err == nil && on, ""
}

func (rt *Router) modeFacts(r *http.Request) (modedetect.Facts, error) {
	f := modedetect.Facts{LocalMode: localmode.Enabled(os.Getenv)}
	f.ManagedVM, _ = managedVM()
	if rt.nodes != nil {
		nodes, err := rt.nodes.ListNodes(r.Context())
		if err != nil {
			return f, err
		}
		f.Agents = len(nodes)
	}
	if rt.k8sClusterRows != nil {
		clusters, err := rt.k8sClusterRows.ListK8sClusters(r.Context())
		if err != nil {
			return f, err
		}
		f.K8sClusters = len(clusters)
	}
	if ss := rt.stackSyncStore(); ss != nil {
		syncs, err := ss.ListEnabledStackSyncs(r.Context())
		if err != nil {
			return f, err
		}
		f.GitSyncs = len(syncs)
	}
	// A desktop operating system outside local mode says nothing about its network role.
	if runtime.GOOS == "linux" {
		f.Network(modeInterfaces())
		f.Firmware(modeReadFile)
	}
	return f, nil
}

// handleGetModeSuggestion handles GET /api/v1/system/mode-suggestion. It makes no outbound call.
func (rt *Router) handleGetModeSuggestion(w http.ResponseWriter, r *http.Request) {
	f, err := rt.modeFacts(r)
	if err != nil {
		rt.internalError(w, "api: gather mode facts failed", err)
		return
	}
	s := modedetect.Detect(f)
	out := modeSuggestionResource{Confidence: s.Confidence, ReasonCode: s.Code, Reason: s.Reason}
	if s.Mode != "" {
		out.Mode = &s.Mode
	}
	writeJSON(w, http.StatusOK, out)
}

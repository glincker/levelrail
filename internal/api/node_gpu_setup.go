package api

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"sync"

	"github.com/glincker/levelrail/internal/gpu"
)

const gpuSetupRemote = "the NVIDIA toolkit can only be installed from here on the control plane server; run the shown commands on the other server"

const (
	gpuSetupRunning   = "running"
	gpuSetupSucceeded = "succeeded"
	gpuSetupFailed    = "failed"
)

type gpuSetupState struct {
	Status string `json:"status,omitempty"`
	Step   string `json:"step,omitempty"`
	Error  string `json:"error,omitempty"`
}

type gpuSetupResource struct {
	NodeID string `json:"node_id"`
	gpu.SetupPlan
	Run gpuSetupState `json:"run"`
}

// One install per process: apt and the docker restart are host wide.
var gpuSetup struct {
	sync.Mutex
	state gpuSetupState
}

func gpuSetupCurrent() gpuSetupState {
	// ref: eca868c5e0c0
	gpuSetup.Lock()
	defer gpuSetup.Unlock()
	return gpuSetup.state
}

func (rt *Router) nvidiaRegistered(ctx context.Context) (bool, error) {
	facts, ok := rt.dockerPinger.(interface {
		RuntimeNames(ctx context.Context) ([]string, error)
	})
	if !ok {
		return false, nil
	}
	names, err := facts.RuntimeNames(ctx)
	return slices.Contains(names, "nvidia"), err
}

func (rt *Router) gpuSetupView(w http.ResponseWriter, r *http.Request) (gpuSetupResource, bool) {
	id := r.PathValue("id")
	if !rt.isLocalGuardNode(id) {
		writeError(w, http.StatusNotImplemented, gpuSetupRemote)
		return gpuSetupResource{}, false
	}
	installed, err := rt.nvidiaRegistered(r.Context())
	if err != nil {
		rt.logger.Warn("api: gpu setup: list runtimes failed", slog.String("error", err.Error()))
	}
	return gpuSetupResource{NodeID: id, SetupPlan: gpu.PlanSetup(gpu.SystemSetupHost{}, installed), Run: gpuSetupCurrent()}, true
}

// handleGetNodeGPUSetup handles GET /api/v1/nodes/{id}/gpu-setup.
func (rt *Router) handleGetNodeGPUSetup(w http.ResponseWriter, r *http.Request) {
	if res, ok := rt.gpuSetupView(w, r); ok {
		writeJSON(w, http.StatusOK, res)
	}
}

// handleStartNodeGPUSetup installs the toolkit in the background; GET reports the step.
func (rt *Router) handleStartNodeGPUSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Confirm bool         `json:"confirm"`
		StepUp  *stepUpProof `json:"step_up,omitempty"`
	}
	if !decodeReq(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "confirm is required: Docker restarts during the install")
		return
	}
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, hostActionsStepUpApp, "install the NVIDIA toolkit", "installing the NVIDIA toolkit"); !ok {
		return
	}
	res, ok := rt.gpuSetupView(w, r)
	if !ok {
		return
	}
	if !res.Supported {
		writeError(w, http.StatusConflict, res.Reason)
		return
	}
	if rt.patchDeployBusy(r.Context()) {
		writeError(w, http.StatusConflict, "a deploy is in progress; install after it finishes")
		return
	}
	gpuSetup.Lock()
	if gpuSetup.state.Status == gpuSetupRunning {
		gpuSetup.Unlock()
		writeError(w, http.StatusConflict, "an install is already running")
		return
	}
	gpuSetup.state = gpuSetupState{Status: gpuSetupRunning}
	gpuSetup.Unlock()
	ctx := context.WithoutCancel(r.Context())
	go func() {
		err := gpu.InstallToolkit(ctx, gpu.SystemSetupHost{}, func(step string) {
			gpuSetup.Lock()
			defer gpuSetup.Unlock()
			gpuSetup.state.Step = step
		}, rt.nvidiaRegistered)
		gpuSetup.Lock()
		defer gpuSetup.Unlock()
		gpuSetup.state.Status = gpuSetupSucceeded
		if err != nil {
			rt.logger.Error("api: gpu setup failed", slog.String("error", err.Error()))
			gpuSetup.state.Status, gpuSetup.state.Error = gpuSetupFailed, err.Error()
		}
	}()
	res.Run = gpuSetupState{Status: gpuSetupRunning}
	writeJSON(w, http.StatusAccepted, res)
}

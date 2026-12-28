package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	codeLockdownUnavailable = "lockdown_unavailable"
	codeLockdownTruncated   = "lockdown_truncated"
	codeLockdownBlocked     = "lockdown_blocked"
	codeLockdownChanged     = "lockdown_changed"
)

// lockdownState is what a lock-down replaced. Revision names the state the
// apply left behind, so an undo never overwrites a later change.
type lockdownState struct {
	Revision       string   `json:"revision"`
	ReadOnlyRootfs *bool    `json:"read_only_rootfs"`
	Tmpfs          []string `json:"tmpfs"`
	// RuntimeReadOnly is the spec-set runtime.read_only, nil when unset.
	RuntimeReadOnly *bool `json:"runtime_read_only,omitempty"`
}

// lockdownRequest carries the paths the caller confirmed, or an undo.
type lockdownRequest struct {
	Tmpfs   []string       `json:"tmpfs"`
	Volumes []string       `json:"volumes"`
	Undo    *lockdownState `json:"undo,omitempty"`
}

type lockdownResult struct {
	App            string         `json:"app"`
	ReadOnlyRootfs *bool          `json:"read_only_rootfs"`
	Tmpfs          []string       `json:"tmpfs"`
	Previous       *lockdownState `json:"previous,omitempty"`
}

func lockdownRevision(svc store.DesiredService) string {
	// ref: 59c7ff806431
	var ro *bool
	if svc.Resources != nil {
		ro = svc.Resources.ReadOnlyRootfs
	}
	raw, _ := json.Marshal(struct {
		RO      *bool
		Runtime *spec.RuntimeOptions
	}{ro, svc.Runtime})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:16]
}

// setLockdown returns svc with the read-only choice and tmpfs list replaced,
// leaving every other resource and runtime field as it was.
func setLockdown(svc store.DesiredService, readOnly, runtimeReadOnly *bool, tmpfs []string) store.DesiredService {
	res := store.ServiceResources{}
	if svc.Resources != nil {
		res = *svc.Resources
	}
	res.ReadOnlyRootfs = readOnly
	if svc.Resources != nil || readOnly != nil {
		svc.Resources = &res
	}
	next := spec.RuntimeOptions{}
	if svc.Runtime != nil {
		next = *svc.Runtime
	}
	next.Tmpfs = tmpfs
	next.ReadOnly = runtimeReadOnly
	svc.Runtime = &next
	if blank, _ := json.Marshal(next); string(blank) == "{}" {
		svc.Runtime = nil
	}
	return svc
}

// withSuggestedTmpfs adds a bounded tmpfs for each path not mounted yet.
func withSuggestedTmpfs(current, paths []string) []string {
	out := slices.Clone(current)
	for _, p := range paths {
		if !slices.ContainsFunc(out, func(e string) bool {
			have, _, _ := strings.Cut(e, ":")
			return have == p
		}) {
			out = append(out, spec.NormalizeTmpfs(p))
		}
	}
	return out
}

func samePaths(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// handleApplyAppLockdown handles POST /api/v1/apps/{name}/lockdown: it sets a
// read-only root with the suggested tmpfs, or undoes that.
func (rt *Router) handleApplyAppLockdown(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req lockdownRequest
	if !decodeReqLimit(w, r, &req, serviceRuntimeBodyLimit) {
		return
	}
	if rt.refuseIfProtected(w, r, name) || rt.refuseIfProtectedEnvironment(w, r, name, hintRuntimeChangeProtected) {
		return
	}
	// The suggestion is computed again here: the client's copy is never trusted.
	var add []string
	if req.Undo == nil {
		seen, ok := rt.observeContainerChanges(w, r, name)
		if !ok {
			return
		}
		s := seen.Lockdown
		switch {
		case !s.Available:
			writeCodedError(w, http.StatusConflict, codeLockdownUnavailable, "no lock-down suggestion is available yet")
			return
		case s.Truncated:
			writeCodedError(w, http.StatusConflict, codeLockdownTruncated, "the suggestion is truncated, so it may miss paths the app writes")
			return
		case len(s.Blocked) > 0:
			writeCodedError(w, http.StatusConflict, codeLockdownBlocked, "the app writes into "+strings.Join(s.Blocked, ", ")+", which a read-only root would break")
			return
		case !samePaths(req.Tmpfs, s.Tmpfs) || !samePaths(req.Volumes, s.Volumes):
			writeCodedError(w, http.StatusPreconditionFailed, codeLockdownChanged, "the suggestion changed since you read it, check again")
			return
		}
		add = s.Tmpfs
	}

	defer lockAppName(name)()
	svc, ok := rt.loadExecApp(w, r, name)
	if !ok {
		return
	}
	if refuseBuildOnly(w, *svc) || (req.Undo == nil && rt.refuseStackReadOnlyRoot(w, r, svc)) {
		return
	}
	var tmpfs, current []string
	var readOnly, runtimeReadOnly, currentRuntimeReadOnly *bool
	if svc.Runtime != nil {
		current, currentRuntimeReadOnly = svc.Runtime.Tmpfs, svc.Runtime.ReadOnly
	}
	if req.Undo != nil {
		if req.Undo.Revision != lockdownRevision(*svc) {
			writeCodedError(w, http.StatusPreconditionFailed, codeLockdownChanged, "the app's settings changed since the lock-down, undo it by hand")
			return
		}
		readOnly, runtimeReadOnly, tmpfs = req.Undo.ReadOnlyRootfs, req.Undo.RuntimeReadOnly, req.Undo.Tmpfs
	} else {
		if len(svc.Files) > 0 {
			writeCodedError(w, http.StatusConflict, codeLockdownUnavailable, "a read-only root cannot be combined with inline files")
			return
		}
		on := true
		readOnly, tmpfs = &on, withSuggestedTmpfs(current, add)
		// A spec-set runtime.read_only would override the choice on the next runtime save.
		if currentRuntimeReadOnly != nil {
			runtimeReadOnly = &on
		}
	}

	next := setLockdown(*svc, readOnly, runtimeReadOnly, tmpfs)
	if next.Runtime != nil {
		if err := next.Runtime.Validate(); err != nil {
			writeCodedError(w, http.StatusUnprocessableEntity, codeInvalidRuntime, err.Error())
			return
		}
	}
	contractDone, ok := rt.envContractWriteGuardService(w, r, svc, &next)
	if !ok {
		return
	}
	// No rebase: a change made since the read must not be decided over.
	next.CheckRev = true
	err := rt.apps.SaveDesiredService(r.Context(), next)
	if errors.Is(err, store.ErrStaleDesiredService) {
		writeCodedError(w, http.StatusPreconditionFailed, codeLockdownChanged, "the app changed while saving, check again")
		return
	}
	if err != nil {
		rt.internalError(w, "api: app lockdown: save failed", err, slog.String("name", name))
		return
	}
	contractDone()

	out := lockdownResult{App: name, ReadOnlyRootfs: readOnly, Tmpfs: tmpfs}
	title := "Lock-down undone, the container is recreated"
	if req.Undo == nil {
		title = "Root filesystem set read-only, the container is recreated"
		previous := lockdownState{Revision: lockdownRevision(next), Tmpfs: current, RuntimeReadOnly: currentRuntimeReadOnly}
		if svc.Resources != nil {
			previous.ReadOnlyRootfs = svc.Resources.ReadOnlyRootfs
		}
		out.Previous = &previous
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Title: title, Keys: []string{"read_only_rootfs", "tmpfs"},
		Detail: "read_only_root " + readOnlyRootfsText(resourcesOrZero(svc.Resources).ReadOnlyRootfs) + " to " + readOnlyRootfsText(readOnly)})
	rt.nudgeReconciler()
	rt.changes.Publish(changeApps, name)
	writeJSON(w, http.StatusOK, out)
}

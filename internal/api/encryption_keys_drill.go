package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/secrets"
)

// EncryptionKeyDrill runs the read-only key checks; file paths are confined by its implementation.
type EncryptionKeyDrill interface {
	Drill(ctx context.Context, candidateKeyFile string) (secrets.DrillReport, error)
	EscrowCheck(ctx context.Context, path string) (secrets.EscrowReport, error)
}

// SetEncryptionKeyDrill enables the drill and escrow-check routes.
func (rt *Router) SetEncryptionKeyDrill(d EncryptionKeyDrill) { rt.encryptionKeys.drill = d }

const (
	auditActionKeyDrill       = "encryption_keys.drill"
	auditActionKeyEscrowCheck = "encryption_keys.escrow_check"
)

type keyDrillRequest struct {
	CandidateKeyFile string       `json:"candidate_key_file"`
	StepUp           *stepUpProof `json:"step_up,omitempty"`
}

type keyEscrowCheckRequest struct {
	Path   string       `json:"path"`
	StepUp *stepUpProof `json:"step_up,omitempty"`
}

// acquireKeyDrill reserves the single drill slot, or answers 501 or 409.
func (rt *Router) acquireKeyDrill(w http.ResponseWriter) bool {
	// ref: bc8b14ad6377
	if rt.encryptionKeys.drill == nil {
		writeError(w, http.StatusNotImplemented, "key drills are not configured on this control plane (no master key loaded)")
		return false
	}
	if !rt.encryptionKeys.drillBusy.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "a key drill or backup check is already running")
		return false
	}
	return true
}

func (rt *Router) writeKeyDrillError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, secrets.ErrKeyPathOutside):
		writeError(w, http.StatusBadRequest, "the key file must be inside the data directory or the backup directory")
	case errors.Is(err, secrets.ErrKeyFileInvalid):
		writeError(w, http.StatusBadRequest, "the key file cannot be read or is not a master key")
	default:
		rt.internalError(w, "api: key drill failed", err)
	}
}

// handleKeyDrill checks that every stored secret unwraps, changing nothing.
//
// handleKeyDrill serves POST /api/v1/system/encryption-keys/drill: a dry run that
// unwraps every stored secret with the active key (and a candidate), changing nothing.
func (rt *Router) handleKeyDrill(w http.ResponseWriter, r *http.Request) {
	var req keyDrillRequest
	if err := decodeJSONBodyLimit(r, &req, stepUpBodyLimit); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !rt.acquireKeyDrill(w) {
		return
	}
	defer rt.encryptionKeys.drillBusy.Store(false)
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, encryptionKeysStepUpApp, "run a key drill", "key drill"); !ok {
		return
	}
	rep, err := rt.encryptionKeys.drill.Drill(r.Context(), strings.TrimSpace(req.CandidateKeyFile))
	if err != nil {
		rt.writeKeyDrillError(w, err)
		return
	}
	rt.auditImageRetention(r, auditActionKeyDrill, "", map[string]any{
		"total": rep.Total, "ok": rep.OK, "failed": rep.Failed, "candidate": rep.Candidate != nil,
	})
	writeJSON(w, http.StatusOK, rep)
}

// handleKeyEscrowCheck checks that a key backup exists and matches the active key.
//
// handleKeyEscrowCheck serves POST /api/v1/system/encryption-keys/escrow-check: whether a
// key backup exists and matches the active key. It reads the key file, so it needs the same
// step-up as the drill, and never returns file content or a resolved path.
func (rt *Router) handleKeyEscrowCheck(w http.ResponseWriter, r *http.Request) {
	var req keyEscrowCheckRequest
	if err := decodeJSONBodyLimit(r, &req, stepUpBodyLimit); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !rt.acquireKeyDrill(w) {
		return
	}
	defer rt.encryptionKeys.drillBusy.Store(false)
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, encryptionKeysStepUpApp, "check a key backup", "key backup check"); !ok {
		return
	}
	rep, err := rt.encryptionKeys.drill.EscrowCheck(r.Context(), strings.TrimSpace(req.Path))
	if err != nil {
		rt.writeKeyDrillError(w, err)
		return
	}
	rt.auditImageRetention(r, auditActionKeyEscrowCheck, "", map[string]any{
		"exists": rep.Exists, "match": rep.Match, "problem": rep.Problem,
	})
	writeJSON(w, http.StatusOK, rep)
}

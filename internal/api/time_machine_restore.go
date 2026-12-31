package api

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/iac"
)

// Notes about what a restore cannot bring back.
const (
	restoreNoteEnvMissing = "env_missing"
	restoreNoteNoData     = "data_not_included"
)

type restoreNote struct {
	Code   string   `json:"code"`
	Kind   iac.Kind `json:"kind"`
	Name   string   `json:"name"`
	Detail string   `json:"detail"`
}

type restoreRequest struct {
	Resources        []iac.ResourceRef `json:"resources"`
	ExpectedPlanHash string            `json:"expected_plan_hash"`
}

type restorePlanResponse struct {
	Plan         *iac.Plan         `json:"plan"`
	Notes        []restoreNote     `json:"notes"`
	CreatedSince []iac.ResourceRef `json:"created_since"`
}

type restoreResponse struct {
	Result           *iac.ApplyResult `json:"result"`
	BeforeSnapshotID int64            `json:"before_snapshot_id"`
	// Undone were deleted and are back through the undo window.
	Undone []iac.ResourceRef `json:"undone"`
}

type restoreInput struct {
	req          iacRequest
	at           time.Time
	notes        []restoreNote
	createdSince []iac.ResourceRef
	undo         []iac.ResourceRef
}

func decodeRestoreRequest(w http.ResponseWriter, r *http.Request) (restoreRequest, bool) {
	// ref: cbcfc82ef56e
	return decodeJSON[restoreRequest](w, r, maxDecodeBodyBytes, decodeMessage(msgInvalidRequestBody))
}

// restoreInput turns a point into an apply request without env and without
// prune. It writes the response itself when ok is false.
func (rt *Router) restoreInput(w http.ResponseWriter, r *http.Request, want []iac.ResourceRef) (in restoreInput, ok bool) {
	row, ok := rt.snapshotByID(w, r, r.PathValue("id"))
	if !ok {
		return in, false
	}
	fail := func(err error) (restoreInput, bool) {
		rt.internalError(w, "api: time machine: restore failed", err)
		return in, false
	}
	files, then, err := snapshotFiles(row)
	if err != nil {
		return fail(err)
	}
	selected, missing, err := iac.SelectFiles(files, want)
	if err != nil {
		return fail(err)
	}
	if len(missing) > 0 || len(selected) == 0 {
		var names []string
		for _, m := range missing {
			names = append(names, string(m.Kind)+"/"+m.Name)
		}
		msg := "this point holds nothing to restore"
		if len(names) > 0 {
			msg = "not in this point: " + strings.Join(names, ", ")
		}
		writeIaCError(w, http.StatusBadRequest, iac.CodeInvalidRequest, msg, nil)
		return in, false
	}
	cur, err := rt.readServerState(r.Context())
	if err != nil {
		return fail(err)
	}
	lostEnv, err := iac.MissingEnv(selected, cur.files)
	if err != nil {
		return fail(err)
	}
	have, err := iac.SnapshotRefs(cur.files)
	if err != nil {
		return fail(err)
	}
	wanted, err := iac.SnapshotRefs(selected)
	if err != nil {
		return fail(err)
	}
	in = restoreInput{at: row.At, notes: []restoreNote{}, createdSince: []iac.ResourceRef{}}
	unreadable := kindSet(then, cur.unreadable)
	for _, ref := range wanted {
		undone := false
		if (ref.Kind == iac.KindApp || ref.Kind == iac.KindDatabase) && !unreadable[ref.Kind] && !slices.Contains(have, ref) {
			undo, err := rt.inUndoWindow(r.Context(), ref)
			if err != nil {
				return fail(err)
			}
			note := restoreNote{Code: restoreNoteNoData, Kind: ref.Kind, Name: ref.Name, Detail: "only the definition comes back, restore data from backups"}
			if undo {
				undone = true
				in.undo = append(in.undo, ref)
				note.Code, note.Detail = restoreNoteUndo, "deleted recently: the undo brings it back with its variables and data, then the saved settings are applied"
			}
			in.notes = append(in.notes, note)
		}
		// The undo brings the variables back with the resource.
		if !undone {
			for _, key := range lostEnv[ref] {
				in.notes = append(in.notes, restoreNote{Code: restoreNoteEnvMissing, Kind: ref.Kind, Name: ref.Name, Detail: key})
			}
		}
	}
	if len(want) == 0 {
		for _, ref := range have {
			if !unreadable[ref.Kind] && !slices.Contains(wanted, ref) {
				in.createdSince = append(in.createdSince, ref)
			}
		}
	}
	stripped, err := iac.StripEnvPlaceholders(selected)
	if err != nil {
		return fail(err)
	}
	for _, f := range stripped {
		in.req.Files = append(in.req.Files, iacFile{Name: f.Name, Content: f.Content})
	}
	return in, true
}

func (rt *Router) handleTimeMachinePlan(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeRestoreRequest(w, r)
	if !ok {
		return
	}
	in, ok := rt.restoreInput(w, r, body.Resources)
	if !ok {
		return
	}
	res, opts, issues := in.req.build()
	opts = rt.belowRootOpts(r, opts)
	if len(issues) > 0 {
		writeIaCInvalid(w, issues)
		return
	}
	st, err := iac.Load(r.Context(), rt.iacDoer(r), res, opts)
	if err != nil {
		rt.internalError(w, "api: time machine: plan failed", err)
		return
	}
	plan := iac.PlanFor(st, res, opts)
	// Snapshots hold no env, so the live keys are not part of the restore.
	for i := range plan.Changes {
		plan.Changes[i].Kept = slices.DeleteFunc(plan.Changes[i].Kept, func(f iac.FieldChange) bool { return strings.HasPrefix(f.Path, "env.") })
	}
	writeJSON(w, http.StatusOK, restorePlanResponse{Plan: &plan, Notes: in.notes, CreatedSince: in.createdSince})
}

func (rt *Router) handleTimeMachineRestore(w http.ResponseWriter, r *http.Request) {
	if rt.refuseApply(w, r) {
		return
	}
	body, ok := decodeRestoreRequest(w, r)
	if !ok {
		return
	}
	if body.ExpectedPlanHash == "" {
		writeIaCError(w, http.StatusBadRequest, iac.CodeInvalidRequest, "expected_plan_hash is required: plan the restore first", nil)
		return
	}
	in, ok := rt.restoreInput(w, r, body.Resources)
	if !ok {
		return
	}
	in.req.ExpectedPlanHash = body.ExpectedPlanHash
	var beforeID int64
	undone := []iac.ResourceRef{}
	// The undo turns a planned create into an update, so the plan is checked again after it.
	in.req.undone = in.undo
	out, ok := rt.applyIaCRequest(w, r, in.req, func() bool {
		row, err := rt.takeSnapshot(r.Context(), snapshotRequest{
			label: "before restore to " + in.at.UTC().Format(time.RFC3339), force: true,
			causes: []snapshotCause{rt.timeMachineRequester(r)},
		})
		if err != nil {
			rt.internalError(w, "api: time machine: the current state could not be recorded, nothing was changed", err)
			return false
		}
		beforeID = row.ID
		var undoOK bool
		undone, undoOK = rt.undoDeleted(w, r, in.undo)
		return undoOK
	})
	if ok {
		writeJSON(w, http.StatusOK, restoreResponse{Result: &out, BeforeSnapshotID: beforeID, Undone: undone})
	}
}

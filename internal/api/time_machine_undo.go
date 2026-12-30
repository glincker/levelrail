package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

const restoreNoteUndo = "undo_restore"

// undoKindOf is the undo window kind for ref, "" when the kind has no undo.
func undoKindOf(k iac.Kind) string {
	// ref: 5ce8dc4b8eb3
	switch k {
	case iac.KindApp:
		return store.RecentlyDeletedApp
	case iac.KindDatabase:
		return store.RecentlyDeletedDatabase
	}
	return ""
}

// inUndoWindow reports whether ref was deleted and can still be undone.
func (rt *Router) inUndoWindow(ctx context.Context, ref iac.ResourceRef) (bool, error) {
	kind := undoKindOf(ref.Kind)
	if kind == "" {
		return false, nil
	}
	_, err := rt.liveDeleted(ctx, kind, ref.Name)
	if errors.Is(err, store.ErrRecentlyDeletedNotFound) {
		return false, nil
	}
	return err == nil, err
}

// undoDeleted brings refs back through the undo route, so its access and approval checks apply.
// Databases go first, apps may link them. When ok is false the response is already written.
func (rt *Router) undoDeleted(w http.ResponseWriter, r *http.Request, refs []iac.ResourceRef) (done []iac.ResourceRef, ok bool) {
	ordered := slices.Clone(refs)
	slices.SortStableFunc(ordered, func(a, b iac.ResourceRef) int {
		return strings.Compare(undoKindOf(b.Kind), undoKindOf(a.Kind))
	})
	d := rt.iacDoer(r)
	done = []iac.ResourceRef{}
	for _, ref := range ordered {
		path := "/api/v1/recently-deleted/" + undoKindOf(ref.Kind) + "/" + url.PathEscape(ref.Name) + "/restore"
		if err := d.Do(r.Context(), http.MethodPost, path, restoreConfirmBody{Confirm: ref.Name}, nil); err != nil {
			status := http.StatusInternalServerError
			var se *iac.StatusError
			if errors.As(err, &se) {
				status = se.Status
			}
			msg := "could not undo the delete of " + string(ref.Kind) + "/" + ref.Name + ": " + err.Error()
			if len(done) > 0 {
				var names []string
				for _, x := range done {
					names = append(names, string(x.Kind)+"/"+x.Name)
				}
				msg += "; already brought back: " + strings.Join(names, ", ")
			}
			writeIaCError(w, status, iac.CodeItemFailed, msg+"; no saved settings were applied", nil)
			return done, false
		}
		done = append(done, ref)
	}
	return done, true
}

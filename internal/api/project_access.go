package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// requireProjectAccess refuses a path-named project the caller's team scope,
// IAM or granted visibility hides, answering like an unknown id so the 404
// never reveals the project exists.
func (rt *Router) requireProjectAccess(ability string, next http.HandlerFunc) http.HandlerFunc {
	// ref: 1c55be202001
	return func(w http.ResponseWriter, r *http.Request) {
		raw := r.PathValue("id")
		refs := []resourceRef{projectRef(raw)}
		// Handlers accept a project name too; policies are written on the id,
		// so authorize the stored id and hand it to the handler.
		p, err := rt.lookupProjectRef(r.Context(), raw)
		found := err == nil
		if found && p.ID != raw {
			refs = append(refs, projectRef(p.ID))
			r.SetPathValue("id", p.ID)
		} else if errors.Is(err, errProjectAmbiguous) {
			// A shared name answers like an unknown one, so it never confirms
			// projects the caller cannot see.
			writeError(w, http.StatusNotFound, "project not found")
			return
		} else if err != nil && !errors.Is(err, store.ErrProjectNotFound) {
			rt.internalError(w, "api: project access lookup failed", err)
			return
		}
		if raw == "" {
			if rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, "project not found"), refs...) {
				next(w, r)
			}
			return
		}
		c, err := rt.newRefCaller(r)
		if err != nil {
			rt.internalError(w, "api: resource ref authz", err)
			return
		}
		// The team gate and the lookup above already read these for this request.
		if scope, ok := r.Context().Value(teamScopeKey{}).(*teamScope); ok {
			c.teams, c.teamsLoaded = scope, true
		}
		if found {
			c.project = p
		}
		denied, err := rt.firstDeniedRefFor(r.Context(), c, ability, refs)
		if err != nil {
			rt.internalError(w, "api: resource ref authz", err)
			return
		}
		if denied != nil {
			writeError(w, http.StatusNotFound, "project not found")
			return
		}
		memo := &projectAccessMemo{caller: *c, project: p, found: found, allowed: map[string]bool{}}
		for _, ref := range refs {
			memo.allowed[projectAccessKey(ability, ref.id)] = true
		}
		next(w, r.WithContext(context.WithValue(r.Context(), projectAccessCtxKey{}, memo)))
	}
}

// projectAccessMemo is the gate's answer for one request: the resolved caller
// and the project it was allowed, so handlers do not resolve them again. It is
// built once per request, never shared across requests, and read only after.
type projectAccessMemo struct {
	caller  refCaller
	project store.Project
	found   bool
	allowed map[string]bool
}

type projectAccessCtxKey struct{}

func projectAccessKey(ability, projectID string) string { return ability + "\x00" + projectID }

func projectAccessFrom(ctx context.Context) *projectAccessMemo {
	m, _ := ctx.Value(projectAccessCtxKey{}).(*projectAccessMemo)
	return m
}

// withoutProjectAccessMemo hides the gate's answer from work that outlives the
// gate decision, such as the steps of a long project run.
func withoutProjectAccessMemo(ctx context.Context) context.Context {
	return context.WithValue(ctx, projectAccessCtxKey{}, (*projectAccessMemo)(nil))
}

// allowsAll reports whether the gate already allowed every ref, which only
// holds for project refs checked with this exact ability.
func (m *projectAccessMemo) allowsAll(ability string, refs []resourceRef) bool {
	for _, ref := range refs {
		if ref.kind != refKindProject || !m.allowed[projectAccessKey(ability, ref.id)] {
			return false
		}
	}
	return true
}

// requestProject loads a project, reusing the record the access gate read.
func (rt *Router) requestProject(r *http.Request, id string) (store.Project, error) {
	if m := projectAccessFrom(r.Context()); m != nil && m.found && m.project.ID == id {
		return m.project, nil
	}
	return rt.projects.GetProject(r.Context(), id)
}

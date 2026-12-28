package api

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
)

type appFollowStore interface {
	FollowApp(ctx context.Context, userID, app string) error
	UnfollowApp(ctx context.Context, userID, app string) error
	ForgetAppFollows(ctx context.Context, app string) error
	ListFollowedApps(ctx context.Context, userID string) ([]string, error)
}

type appFollowResource struct {
	App       string `json:"app"`
	Following bool   `json:"following"`
	// PushReady is false until this account registers a browser for push.
	PushReady bool `json:"push_ready"`
}

type followedAppsResource struct {
	Apps []string `json:"apps"`
}

// followCaller resolves the account and store a follow request acts on.
func (rt *Router) followCaller(w http.ResponseWriter, r *http.Request) (appFollowStore, string, bool, bool) {
	// ref: d188689aad47
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return nil, "", false, false
	}
	st, ok := rt.apps.(appFollowStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "following apps is not available on this store")
		return nil, "", false, false
	}
	return st, userID, viaSession, true
}

func (rt *Router) followState(ctx context.Context, st appFollowStore, userID, app string) (appFollowResource, error) {
	apps, err := st.ListFollowedApps(ctx, userID)
	if err != nil {
		return appFollowResource{}, err
	}
	out := appFollowResource{App: app, Following: slices.Contains(apps, app)}
	if rt.pushSubscriptions != nil {
		subs, err := rt.pushSubscriptions.ListPushSubscriptionsForUser(ctx, userID)
		if err != nil {
			return appFollowResource{}, err
		}
		out.PushReady = len(subs) > 0
	}
	return out, nil
}

// handleGetAppFollow answers GET /api/v1/apps/{name}/follow.
func (rt *Router) handleGetAppFollow(w http.ResponseWriter, r *http.Request) {
	st, userID, _, ok := rt.followCaller(w, r)
	if !ok {
		return
	}
	out, err := rt.followState(r.Context(), st, userID, r.PathValue("name"))
	if err != nil {
		rt.internalError(w, "api: get app follow failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutAppFollow answers PUT /api/v1/apps/{name}/follow.
func (rt *Router) handlePutAppFollow(w http.ResponseWriter, r *http.Request) {
	rt.changeAppFollow(w, r, true)
}

// handleDeleteAppFollow answers DELETE /api/v1/apps/{name}/follow.
func (rt *Router) handleDeleteAppFollow(w http.ResponseWriter, r *http.Request) {
	rt.changeAppFollow(w, r, false)
}

func (rt *Router) changeAppFollow(w http.ResponseWriter, r *http.Request, follow bool) {
	st, userID, viaSession, ok := rt.followCaller(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	change, event := st.UnfollowApp, "app.follow.removed"
	if follow {
		if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app not found"), appRef(name)) {
			return
		}
		change, event = st.FollowApp, "app.follow.added"
	}
	if err := change(r.Context(), userID, name); err != nil {
		rt.internalError(w, "api: change app follow failed", err, slog.String("app", name))
		return
	}
	rt.recordAccountAction(r, userID, viaSession, event, http.StatusOK)
	out, err := rt.followState(r.Context(), st, userID, name)
	if err != nil {
		rt.internalError(w, "api: get app follow failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleListMyFollows answers GET /api/v1/me/follows with the apps the caller can still read.
func (rt *Router) handleListMyFollows(w http.ResponseWriter, r *http.Request) {
	st, userID, _, ok := rt.followCaller(w, r)
	if !ok {
		return
	}
	names, err := st.ListFollowedApps(r.Context(), userID)
	if err != nil {
		rt.internalError(w, "api: list followed apps failed", err)
		return
	}
	out := followedAppsResource{Apps: []string{}}
	for _, n := range names {
		denied, err := rt.firstDeniedRef(r, AbilityRead, []resourceRef{appRef(n)})
		if err != nil {
			rt.internalError(w, "api: list followed apps: authz failed", err)
			return
		}
		if denied == nil {
			out.Apps = append(out.Apps, n)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// forgetAppFollows drops a deleted app's follows, so a later app of the same name starts unfollowed.
func (rt *Router) forgetAppFollows(ctx context.Context, app string) {
	st, ok := rt.apps.(appFollowStore)
	if !ok {
		return
	}
	if err := st.ForgetAppFollows(ctx, app); err != nil {
		rt.logger.Warn("api: delete app: drop follows failed", slog.String("error", err.Error()), slog.String("name", app))
	}
}

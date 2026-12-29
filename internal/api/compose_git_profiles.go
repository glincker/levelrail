package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// composeProfileStore keeps the profiles repository deploys enable and who last changed them or the compose file; *store.DB satisfies it.
type composeProfileStore interface {
	GetComposeAppProfiles(ctx context.Context, appID string) ([]string, error)
	SetComposeAppProfiles(ctx context.Context, appID string, profiles []string, changedBy string) error
	SetComposeAppPathChanger(ctx context.Context, appID, changedBy string) error
	ComposeAppChangers(ctx context.Context, appID string) (profilesBy, pathBy string, err error)
}

// composeProfileName is the profile name form of the Compose specification.
var composeProfileName = lazyre.New(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

type pinnedProfilesKey struct{}

// withPinnedProfiles makes a replay use the profiles its approval was filed with, even when there were none.
func withPinnedProfiles(ctx context.Context, profiles []string) context.Context {
	// ref: 3434b2db80fc
	return context.WithValue(ctx, pinnedProfilesKey{}, profiles)
}

// repoDeployProfiles is what a repository deploy of name enables now. An error must stop the deploy,
// because deploying without a chosen profile would remove its running services.
func (rt *Router) repoDeployProfiles(ctx context.Context, name string) ([]string, error) {
	if pinned, ok := ctx.Value(pinnedProfilesKey{}).([]string); ok {
		return pinned, nil
	}
	s, ok := rt.apps.(composeProfileStore)
	if !ok {
		return nil, nil
	}
	return s.GetComposeAppProfiles(ctx, name)
}

type composeProfilesResource struct {
	// Selected is what the next repository deploy enables.
	Selected []string `json:"selected"`
	// Available is every profile the last deployed compose file declares.
	Available []string `json:"available"`
}

type setComposeProfilesRequest struct {
	Profiles []string `json:"profiles"`
}

func (rt *Router) composeProfilesReady(w http.ResponseWriter, r *http.Request, name string) (composeProfileStore, bool) {
	s, ok := rt.apps.(composeProfileStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "compose profiles are not configured on this control plane")
		return nil, false
	}
	if _, err := rt.composeMembers(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "compose app not found")
		return nil, false
	} else if err != nil {
		rt.internalError(w, "api: compose profiles: list services failed", err, slog.String("name", name))
		return nil, false
	}
	return s, true
}

func (rt *Router) declaredComposeProfiles(ctx context.Context, name string) ([]string, error) {
	rev, found, err := rt.lastComposeRevision(ctx, name)
	if err != nil {
		return nil, err
	}
	if !found {
		return []string{}, nil
	}
	f, err := compose.Parse([]byte(rev.Compose))
	if err != nil {
		return nil, err
	}
	return f.Profiles(), nil
}

func (rt *Router) writeComposeProfiles(w http.ResponseWriter, r *http.Request, s composeProfileStore, name string) {
	selected, err := s.GetComposeAppProfiles(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: compose profiles: load failed", err, slog.String("name", name))
		return
	}
	available, err := rt.declaredComposeProfiles(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: compose profiles: read compose file failed", err, slog.String("name", name))
		return
	}
	if selected == nil {
		selected = []string{}
	}
	writeJSON(w, http.StatusOK, composeProfilesResource{Selected: selected, Available: available})
}

// handleGetComposeProfiles serves GET /api/v1/apps/{name}/compose-profiles.
func (rt *Router) handleGetComposeProfiles(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if s, ok := rt.composeProfilesReady(w, r, name); ok {
		rt.writeComposeProfiles(w, r, s, name)
	}
}

// handleSetComposeProfiles saves which compose profiles an app runs. It changes what the next
// repository deploy starts; approvals already filed keep the profiles they were filed with.
func (rt *Router) handleSetComposeProfiles(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s, ok := rt.composeProfilesReady(w, r, name)
	if !ok {
		return
	}
	const badProfiles = "send {\"profiles\": [...]}; an empty list turns every profile off"
	req, ok := decodeJSON[setComposeProfilesRequest](w, r, 4<<10, decodeMessage(badProfiles))
	if !ok {
		return
	}
	if req.Profiles == nil {
		writeError(w, http.StatusBadRequest, badProfiles)
		return
	}
	profiles := make([]string, 0, len(req.Profiles))
	for _, p := range req.Profiles {
		p = strings.TrimSpace(p)
		if !composeProfileName.MatchString(p) {
			writeError(w, http.StatusBadRequest, "profile names use letters, digits, dot, dash and underscore")
			return
		}
		profiles = append(profiles, p)
	}
	slices.Sort(profiles)
	by, err := rt.changerKey(r)
	if err != nil {
		rt.internalError(w, "api: compose profiles: resolve caller failed", err, slog.String("name", name))
		return
	}
	if err := s.SetComposeAppProfiles(r.Context(), name, slices.Compact(profiles), by); err != nil {
		rt.internalError(w, "api: compose profiles: save failed", err, slog.String("name", name))
		return
	}
	rt.writeComposeProfiles(w, r, s, name)
}

// changerKey names the caller of r the way approvals bar people, see barredKey.
func (rt *Router) changerKey(r *http.Request) (string, error) {
	typ, id, _, ok := rt.currentActor(r)
	if !ok {
		return "", errors.New("caller unknown")
	}
	human, err := rt.approvalHuman(r.Context(), typ, id)
	if err != nil {
		return "", err
	}
	return barredKey(human, typ, id), nil
}

// noteComposePathChange records the caller of r as the one who changed name's compose file.
func (rt *Router) noteComposePathChange(r *http.Request, name string) error {
	s, ok := rt.apps.(composeProfileStore)
	if !ok {
		return nil
	}
	by, err := rt.changerKey(r)
	if err != nil {
		return err
	}
	return s.SetComposeAppPathChanger(r.Context(), name, by)
}

// lastComposeRevision is the compose file and options deployed last; found is false when there is none.
func (rt *Router) lastComposeRevision(ctx context.Context, name string) (rev store.ComposeRevision, found bool, err error) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		return rev, false, nil
	}
	rev, err = revs.GetComposeRevision(ctx, name, 0)
	if errors.Is(err, store.ErrComposeRevisionNotFound) {
		return rev, false, nil
	}
	return rev, err == nil, err
}

// sortedProfiles returns a sorted copy without duplicates, never nil.
func sortedProfiles(profiles []string) []string {
	out := append([]string{}, profiles...)
	slices.Sort(out)
	return slices.Compact(out)
}

// composeChangersOf returns who chose what hr would change against the last deploy, so they cannot approve it.
// Without a deploy to compare with, a recorded change counts as one.
func (rt *Router) composeChangersOf(ctx context.Context, name string, hr deploy.HeldRequest) ([]string, error) {
	s, ok := rt.apps.(composeProfileStore)
	if !ok || hr.ComposePath == "" {
		return nil, nil
	}
	profilesBy, pathBy, err := s.ComposeAppChangers(ctx, name)
	if err != nil {
		return nil, err
	}
	last, found, err := rt.lastComposeRevision(ctx, name)
	if err != nil {
		return nil, err
	}
	var out []string
	if profilesBy != "" && (!found || !slices.Equal(sortedProfiles(hr.Profiles), sortedProfiles(last.Profiles))) {
		out = append(out, profilesBy)
	}
	if pathBy != "" && (!found || hr.ComposePath != last.RepoPath) {
		out = append(out, pathBy)
	}
	return out, nil
}

// approvalComposeChange is what an approval of a compose deploy releases. profiles is nil for any other approval;
// deployed is nil when a was decided or the last deploy cannot be read.
func (rt *Router) approvalComposeChange(ctx context.Context, a store.DeployApproval) (path string, profiles, deployed []string) {
	req, ok := rt.heldRequestOf(ctx, a.HeldAttemptID)
	if !ok || (req.ComposePath == "" && req.Kind != deploy.HeldKindCompose) {
		return "", nil, nil
	}
	profiles = sortedProfiles(req.Profiles)
	if a.Status != store.DeployApprovalStatusPending && a.Status != store.DeployApprovalStatusApproving {
		return req.ComposePath, profiles, nil
	}
	last, found, err := rt.lastComposeRevision(ctx, a.ServiceName)
	if err != nil {
		rt.logger.Warn("api: deploy approval: read the last compose deploy failed", slog.String("id", a.ID), slog.String("error", err.Error()))
	}
	if found {
		deployed = sortedProfiles(last.Profiles)
	}
	return req.ComposePath, profiles, deployed
}

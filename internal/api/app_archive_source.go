package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
	"github.com/glincker/levelrail/kit/ticker"
)

const (
	defaultArchiveSourceInterval = 15 * time.Minute
	archiveSourceMetaLimit       = 4 << 20
	archiveSourceMetaTimeout     = 30 * time.Second
	auditActionArchiveDeploy     = "app.deploy.archive_source"
)

// Seams for tests: the release API and the client that reads it.
var (
	archiveReleaseAPI = "https://api.github.com/repos/"
	archiveMetaClient = netguard.NewClient
)

type archiveSourceStore interface {
	SaveAppArchiveSource(ctx context.Context, s store.AppArchiveSource) error
	SaveAppArchiveResult(ctx context.Context, s store.AppArchiveSource) error
	GetAppArchiveSource(ctx context.Context, app string) (*store.AppArchiveSource, error)
	ListReleaseArchiveSources(ctx context.Context) ([]store.AppArchiveSource, error)
	DeleteAppArchiveSource(ctx context.Context, app string) error
}

type archiveSourceRequest struct {
	Kind      string `json:"kind"`
	URL       string `json:"url,omitempty"`
	Repo      string `json:"repo,omitempty"`
	Asset     string `json:"asset,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	BuildType string `json:"build_type"`
}

type archiveSourceResource struct {
	Configured bool `json:"configured"`
	archiveSourceRequest
	LastVersion string     `json:"last_version"`
	LastError   string     `json:"last_error"`
	CheckedAt   *time.Time `json:"checked_at"`
}

type archiveSourceDeployResource struct {
	DeployID string `json:"deploy_id"`
	Version  string `json:"version"`
}

func toArchiveSourceResource(s *store.AppArchiveSource) archiveSourceResource {
	// ref: db47a31de309
	if s == nil {
		return archiveSourceResource{}
	}
	out := archiveSourceResource{Configured: true, LastVersion: s.LastVersion, LastError: s.LastError,
		archiveSourceRequest: archiveSourceRequest{Kind: s.Kind, URL: s.URL, Repo: s.Repo, Asset: s.Asset, SHA256: s.SHA256, BuildType: s.BuildType}}
	if !s.CheckedAt.IsZero() {
		out.CheckedAt = &s.CheckedAt
	}
	return out
}

// archiveSource loads the app and its source, writing the response on failure.
func (rt *Router) archiveSource(w http.ResponseWriter, r *http.Request) (archiveSourceStore, *store.AppArchiveSource, bool) {
	st, ok := rt.gitSources.(archiveSourceStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "archive sources are not configured on this control plane")
		return nil, nil, false
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), r.PathValue("name")); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, nil, false
	} else if err != nil {
		rt.internalError(w, "api: archive source: load app", err)
		return nil, nil, false
	}
	src, err := st.GetAppArchiveSource(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.internalError(w, "api: archive source: load", err)
		return nil, nil, false
	}
	return st, src, true
}

// handleGetArchiveSource reports where an app's release archive comes from.
func (rt *Router) handleGetArchiveSource(w http.ResponseWriter, r *http.Request) {
	if _, src, ok := rt.archiveSource(w, r); ok {
		writeJSON(w, http.StatusOK, toArchiveSourceResource(src))
	}
}

// handlePutArchiveSource sets the source; release sources then follow new releases as the caller.
func (rt *Router) handlePutArchiveSource(w http.ResponseWriter, r *http.Request) {
	st, old, ok := rt.archiveSource(w, r)
	if !ok {
		return
	}
	if rt.refuseBindMountApps(w, r, r.PathValue("name")) {
		return
	}
	req, ok := decodeJSON[archiveSourceRequest](w, r, 1<<12)
	if !ok {
		return
	}
	actorType, actorID, _, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	src := store.AppArchiveSource{AppName: r.PathValue("name"), Kind: req.Kind, URL: req.URL, Repo: req.Repo, Asset: req.Asset,
		SHA256: req.SHA256, BuildType: req.BuildType, EnabledByType: actorType, EnabledByID: actorID}
	if err := deploy.ValidateArchiveSource(&src); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if old != nil && old.Kind == src.Kind && old.Repo == src.Repo && old.Asset == src.Asset && old.URL == src.URL {
		src.LastVersion = old.LastVersion
	}
	if err := st.SaveAppArchiveSource(r.Context(), src); err != nil {
		rt.internalError(w, "api: archive source: save", err)
		return
	}
	writeJSON(w, http.StatusOK, toArchiveSourceResource(&src))
}

// handleDeleteArchiveSource removes the source.
func (rt *Router) handleDeleteArchiveSource(w http.ResponseWriter, r *http.Request) {
	st, _, ok := rt.archiveSource(w, r)
	if !ok {
		return
	}
	if err := st.DeleteAppArchiveSource(r.Context(), r.PathValue("name")); err != nil {
		rt.internalError(w, "api: archive source: delete", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleDeployArchiveSource downloads, verifies and deploys the source now, as the caller.
func (rt *Router) handleDeployArchiveSource(w http.ResponseWriter, r *http.Request) {
	st, src, ok := rt.archiveSource(w, r)
	if !ok {
		return
	}
	if src == nil {
		writeError(w, http.StatusNotFound, "this app has no archive source")
		return
	}
	if rt.refuseBindMountApps(w, r, src.AppName) {
		return
	}
	actorType, actorID, _, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	run := *src
	run.EnabledByType, run.EnabledByID, run.LastVersion = actorType, actorID, ""
	out, serr := rt.deployArchive(r.Context(), run)
	if serr != nil {
		writeError(w, serr.status, serr.msg)
		return
	}
	src.LastVersion, src.LastError, src.CheckedAt = out.Version, "", time.Now()
	if err := st.SaveAppArchiveResult(r.Context(), *src); err != nil {
		rt.internalError(w, "api: archive source: record deploy", err)
		return
	}
	writeJSON(w, http.StatusAccepted, out)
}

// releaseToken is the app's own git credential, and only when the release repo is its git source.
func (rt *Router) releaseToken(ctx context.Context, src store.AppArchiveSource) string {
	if src.Kind != store.ArchiveSourceRelease || rt.gitSources == nil {
		return ""
	}
	gs, err := rt.gitSources.GetGitSource(ctx, src.AppName)
	if err != nil || gs == nil || !sameRepoURL(gs.RepoURL, "https://github.com/"+src.Repo) {
		return ""
	}
	token, _ := rt.cloneCredential(ctx, src.AppName, gs.RepoURL, gs.AppAuth)
	return token
}

// assetRequest picks the URL and headers for a release file. The token only ever goes to the release API.
func assetRequest(public, api, token string) (string, http.Header) {
	if token == "" || !strings.HasPrefix(api, archiveReleaseAPI) {
		return public, http.Header{}
	}
	return api, http.Header{"Authorization": {"Bearer " + token}, "Accept": {"application/octet-stream"}}
}

func (rt *Router) fetchArchiveMeta(ctx context.Context, url string, header http.Header) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, archiveSourceMetaTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	maps.Copy(req.Header, header)
	resp, err := archiveMetaClient().Do(req) //nolint:gosec // sent through the SSRF-guarded client
	if err != nil {
		return nil, errors.New(fetchErrDetail(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, archiveSourceMetaLimit))
}

// resolveArchive names the version, download URL and expected digest of a source.
func (rt *Router) resolveArchive(ctx context.Context, src store.AppArchiveSource, token string) (deploy.ReleaseAsset, error) {
	if src.Kind == store.ArchiveSourceURL {
		return deploy.ReleaseAsset{Version: src.SHA256, URL: src.URL, SHA256: src.SHA256}, nil
	}
	auth := http.Header{}
	if token != "" {
		auth.Set("Authorization", "Bearer "+token)
	}
	body, err := rt.fetchArchiveMeta(ctx, archiveReleaseAPI+src.Repo+"/releases/latest", auth)
	if err != nil {
		return deploy.ReleaseAsset{}, fmt.Errorf("read the latest release of %s: %w", src.Repo, err)
	}
	asset, err := deploy.PickReleaseAsset(body, src.Asset)
	if err != nil || asset.SHA256 != "" {
		return asset, err
	}
	sumURL, sumHeader := assetRequest(asset.ChecksumURL, asset.ChecksumAPIURL, token)
	sum, err := rt.fetchArchiveMeta(ctx, sumURL, sumHeader)
	if err != nil {
		return asset, fmt.Errorf("read the checksum file: %w", err)
	}
	asset.SHA256, err = deploy.ParseChecksumFile(sum)
	return asset, err
}

func fileSHA256(f *os.File) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, 1<<62)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// deployArchive runs the unattended-safe gates, then builds the verified archive as src's requester.
// An empty DeployID with no error means the version is already deployed.
func (rt *Router) deployArchive(ctx context.Context, src store.AppArchiveSource) (archiveSourceDeployResource, *sourceURLError) {
	var none archiveSourceDeployResource
	fail := func(status int, msg string) (archiveSourceDeployResource, *sourceURLError) {
		return none, &sourceURLError{status, msg}
	}
	if err := rt.appLockError(ctx, src.AppName); err != nil {
		return fail(http.StatusLocked, err.Error())
	}
	token := rt.releaseToken(ctx, src)
	asset, err := rt.resolveArchive(ctx, src, token)
	if err != nil {
		return fail(http.StatusBadGateway, err.Error())
	}
	if src.LastVersion == asset.Version {
		return archiveSourceDeployResource{Version: asset.Version}, nil
	}
	name := src.AppName
	existing, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return fail(http.StatusNotFound, "app not found")
	}
	if allowed, err := rt.requesterMayStillDeploy(ctx, name, src.EnabledByType, src.EnabledByID, true, false); err != nil {
		return fail(http.StatusInternalServerError, "could not check deploy access")
	} else if !allowed {
		return fail(http.StatusForbidden, requesterLostDeployReason)
	}
	if msg, err := rt.bindMountRequesterRefusal(withAgentRoute(ctx, deployRoutePattern), existing.BindMounts, name, src.EnabledByType, src.EnabledByID); err != nil {
		return fail(http.StatusInternalServerError, "could not check deploy access")
	} else if msg != "" {
		return fail(http.StatusForbidden, msg)
	}
	if _, protected, err := rt.scheduledDeployEnvironment(ctx, *existing); err != nil {
		return fail(http.StatusInternalServerError, "could not read the app's environment")
	} else if protected {
		return fail(http.StatusConflict, "protected environments take an approved image deploy, not an archive source")
	}
	if frozen, reason, err := rt.freezeCheck(ctx, name); err != nil {
		return fail(http.StatusInternalServerError, "could not check deploy freezes")
	} else if frozen {
		return fail(http.StatusLocked, "deploy freeze: "+reason)
	}
	st := rt.uploadStore()
	if st == nil {
		return fail(http.StatusNotImplemented, "source upload is not configured on this control plane")
	}
	fileURL, fileHeader := assetRequest(asset.URL, asset.APIURL, token)
	u, serr := parsePagesSourceURL(fileURL)
	if serr != nil {
		return none, serr
	}
	f, serr := rt.downloadPagesSource(ctx, u, fileHeader)
	if serr != nil {
		return none, serr
	}
	defer discardSpool(f)
	if sum, err := fileSHA256(f); err != nil || sum != asset.SHA256 {
		return fail(http.StatusUnprocessableEntity, "the archive does not match its sha256 checksum")
	}
	hash, _, serr := rt.storeSourceArchive(ctx, st, name, f)
	if serr != nil {
		return none, serr
	}
	req := triggerBuildRequest{UploadHash: hash, Build: triggerBuildBuildInput{Type: src.BuildType}}
	upload, status, msg := rt.prepareUploadBuild(name, &req, src.BuildType)
	if status != 0 {
		return fail(status, msg)
	}
	next := *existing
	refusal, contractDone := rt.envContractDeployRefusal(ctx, &next, appEventActorSystem)
	if refusal != "" {
		return fail(http.StatusConflict, refusal)
	}
	buildReq := rt.manualBuildRequestFor(ctx, name, next, req, src.BuildType)
	if err := rt.applyStoredStaticSettings(ctx, name, req, src.BuildType, &buildReq); err != nil {
		return fail(http.StatusInternalServerError, "could not load the app's build settings")
	}
	rt.applyAppBuildSettings(ctx, name, &buildReq)

	rt.buildStartMu.Lock()
	// Again here: the download can take long enough for someone to protect the app.
	if err := rt.appLockError(ctx, name); err != nil {
		rt.buildStartMu.Unlock()
		return fail(http.StatusLocked, err.Error())
	}
	busy := rt.hasRunningDeployAttempt(ctx, name)
	if rt.deploySafety != nil {
		busy = busy || rt.buildsHeld(ctx) || rt.deployBlocker(ctx, name)
	}
	if busy {
		rt.buildStartMu.Unlock()
		return fail(http.StatusConflict, "a deploy for this app is already running or builds are held, try again")
	}
	// The build outlives this request.
	run := rt.beginManualBuild(withUploadCommitMeta(context.WithoutCancel(ctx), upload), next, buildReq, src.BuildType, store.DeployAttemptSourceUpload, "", "", false)
	rt.buildStartMu.Unlock()
	run.repoURL, run.ref = req.RepoURL, req.Ref
	go rt.runManualBuild(run) //nolint:gosec // the build outlives the request; runManualBuild derives its own context
	contractDone()
	rt.auditSystemEvent(ctx, "archive-source", auditActionArchiveDeploy, fmt.Sprintf("%s: %s from %s", name, asset.Version, u.Hostname()))
	return archiveSourceDeployResource{DeployID: run.id, Version: asset.Version}, nil
}

// RunArchiveSources deploys new releases of release sources until ctx is done.
func (rt *Router) RunArchiveSources(ctx context.Context) error {
	next := func() time.Duration {
		return ticker.Safe(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyArchiveSourceInterval), defaultArchiveSourceInterval)
	}
	t := time.NewTimer(next())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			rt.checkArchiveSources(ctx)
			t.Reset(next())
		}
	}
}

func (rt *Router) checkArchiveSources(ctx context.Context) {
	st, ok := rt.gitSources.(archiveSourceStore)
	if !ok {
		return
	}
	list, err := st.ListReleaseArchiveSources(ctx)
	if err != nil {
		rt.logger.Warn("api: archive sources: list", slog.String("error", err.Error()))
		return
	}
	for _, src := range list {
		out, serr := rt.deployArchive(ctx, src)
		src.CheckedAt = time.Now()
		if serr != nil {
			// The version is left alone, so the next check tries it again.
			src.LastError = serr.msg
			rt.logger.Warn("api: archive source deploy failed", slog.String("app", src.AppName), slog.String("error", serr.msg))
		} else {
			src.LastError, src.LastVersion = "", out.Version
		}
		if err := st.SaveAppArchiveResult(ctx, src); err != nil {
			rt.logger.Warn("api: archive source: record check", slog.String("app", src.AppName), slog.String("error", err.Error()))
		}
	}
}

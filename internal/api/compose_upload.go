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
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy/secretscan"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/spool"
	"github.com/glincker/levelrail/internal/store"
)

// maxNamedSecretFiles bounds how many paths a refusal names; it is a message format, not a tunable.
const maxNamedSecretFiles = 5

// composeUploadDirPrefix names the unpacked projects, so the sweep finds what a crash left.
const composeUploadDirPrefix = "compose-upload-"

const hintComposeUploadProtected = "deploy the stack from its git repository so the deploy goes through approval"

// composeUploadFileNames are tried in order when the request names no compose_path.
var composeUploadFileNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// composeUploadRequest is the optional "request" part, sent before the "archive" part.
type composeUploadRequest struct {
	ComposePath string            `json:"compose_path,omitempty"`
	Variables   map[string]string `json:"variables,omitempty"`
}

// treeSecretScanner is the deploy-time directory scan; *secretscan.Service has it.
type treeSecretScanner interface {
	BeforeDeploy(ctx context.Context, in secretscan.Input) error
}

// composeUpload is one received project, unpacked under dir.
type composeUpload struct {
	req    composeUploadRequest
	dir    string
	commit string
}

// handleDeployComposeUpload deploys a compose project sent as a multipart zip or gzip tar, building its build: services.
//
// The archive is untrusted and never stored. A caller that accepts
// application/x-ndjson gets log lines and keepalives while the build runs.
func (rt *Router) handleDeployComposeUpload(w http.ResponseWriter, r *http.Request) {
	// ref: 831ba29802a2
	name := r.PathValue("name")
	if err := spec.ValidateServiceName(name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !rt.composeUploadGate(w, r, name) {
		return
	}
	if rt.shutdown.isDraining() {
		writeError(w, http.StatusServiceUnavailable, "the control plane is shutting down, retry shortly")
		return
	}
	if rt.refuseLowDisk(w, diskguard.OpBuild) {
		return
	}
	release, ok := rt.composeUploads.acquire(int64(rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyComposeUploadConcurrency)))
	if !ok {
		writeError(w, http.StatusTooManyRequests, "too many folder deploys are running, try again shortly")
		return
	}
	defer release()
	rt.shutdown.deploys.Add(1)
	defer rt.shutdown.deploys.Done()
	// The server wide read timeout is for small bodies; this one may bring a whole project.
	conn := http.NewResponseController(w)
	_ = conn.SetReadDeadline(time.Now().Add(rt.composeDeployTimeout(r.Context())))
	up, cleanup, status, msg := rt.receiveComposeUpload(w, r)
	defer cleanup()
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	// The server notices a closed connection only once the body has been read to its end.
	_, _ = io.Copy(io.Discard, r.Body)
	_ = conn.SetReadDeadline(time.Time{})
	if !strings.Contains(r.Header.Get("Accept"), ndjsonContentType) {
		rt.runComposeUpload(w, r, name, up, nil)
		return
	}
	stream := newComposeUploadStream(w, rt.changesHeartbeat(r.Context()))
	rec := httptest.NewRecorder()
	rec.Header().Set(requestIDHeader, w.Header().Get(requestIDHeader))
	defer func() { stream.finish(rec) }()
	rt.runComposeUpload(rec, r, name, up, stream.log)
}

// composeUploadGate runs before the body is read, once the app lock is held, and again right
// before the commit: the name, the caller and every gate can change while a project uploads or builds.
func (rt *Router) composeUploadGate(w http.ResponseWriter, r *http.Request, name string) bool {
	if !rt.reauthorizeStack(w, r, name) || rt.refuseIfEmergencyLocked(w, r) {
		return false
	}
	members, err := rt.composeMembers(r.Context(), name)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		rt.internalError(w, "api: compose upload: list services failed", err, slog.String("name", name))
		return false
	}
	names := []string{name}
	for _, m := range members {
		names = append(names, m.Name)
	}
	for _, n := range names {
		if !rt.deployGateWithHint(w, r, n, hintComposeUploadProtected) {
			return false
		}
	}
	return true
}

// reauthorizeStack repeats the route's deploy check on name with nothing remembered from the
// start of the request, so a session or token that ended meanwhile is refused too.
func (rt *Router) reauthorizeStack(w http.ResponseWriter, r *http.Request, name string) bool {
	fresh := r.WithContext(authMemoBypass(r.Context()))
	deny := notFoundAs(http.StatusNotFound, "app not found")
	if !rt.stillAuthorized(fresh.Context(), fresh, AbilityDeploy, resourcePrefixApp+name) {
		writeError(w, deny.status, deny.msg)
		return false
	}
	return rt.authorizeRefs(w, fresh, AbilityDeploy, deny, appRef(name))
}

// CleanupComposeUploads removes unpacked projects a crash left behind. One is kept while another
// process may still use it: unpacking, the lock wait and the build each take one deploy timeout at most.
func (rt *Router) CleanupComposeUploads(ctx context.Context) {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		rt.logger.Warn("api: compose upload cleanup failed", slog.String("error", err.Error()))
		return
	}
	cutoff := time.Now().Add(-spool.MaxAge() - 3*rt.composeDeployTimeout(ctx))
	removed := 0
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), composeUploadDirPrefix) {
			continue
		}
		if info, err := e.Info(); err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(os.TempDir(), e.Name())); err != nil {
			rt.logger.Warn("api: compose upload cleanup failed", slog.String("error", err.Error()))
			continue
		}
		removed++
	}
	if removed > 0 {
		rt.logger.InfoContext(ctx, "api: leftover compose uploads removed", slog.Int("removed", removed))
	}
}

// receiveComposeUpload reads the multipart body and unpacks it into a private directory. cleanup is never nil.
func (rt *Router) receiveComposeUpload(w http.ResponseWriter, r *http.Request) (up composeUpload, cleanup func(), status int, msg string) {
	var files []*os.File
	cleanup = func() {
		for _, f := range files {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
		if up.dir != "" {
			_ = os.RemoveAll(up.dir)
		}
	}
	limit := int64(rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyUploadMaxBytes))
	// Room for the request part and the multipart framing on top of the archive.
	r.Body = http.MaxBytesReader(w, r.Body, limit+2*maxDecodeBodyBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		return up, cleanup, http.StatusBadRequest, "send multipart/form-data with an archive part (zip or gzip tar)"
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return up, cleanup, http.StatusBadRequest, "the archive part is missing"
		}
		if err != nil {
			return up, cleanup, http.StatusBadRequest, "could not read the upload, try again"
		}
		switch part.FormName() {
		case "request":
			if err := decodeComposeUploadRequest(part, &up.req); err != nil {
				return up, cleanup, http.StatusBadRequest, err.Error()
			}
		case "archive":
			dir, commit, status, msg := rt.unpackComposeArchive(r.Context(), part, limit, &files)
			up.dir, up.commit = dir, commit
			return up, cleanup, status, msg
		default:
			return up, cleanup, http.StatusBadRequest, "unknown part, send request then archive"
		}
	}
}

func decodeComposeUploadRequest(part io.Reader, req *composeUploadRequest) error {
	if err := decodeJSONPart(part, maxDecodeBodyBytes, req); err != nil {
		return errors.New("the request part is not valid JSON")
	}
	for k := range req.Variables {
		if !composeVariableRe.MatchString(k) {
			return errors.New("variable name is not valid: " + k)
		}
	}
	if req.ComposePath == "" {
		return nil
	}
	clean, err := validateComposeRepoPath(req.ComposePath)
	req.ComposePath = clean
	return err
}

// unpackComposeArchive spools the part, then extracts it with the limits every upload has.
// The returned commit is the archive's own hash, so equal content reuses its images.
func (rt *Router) unpackComposeArchive(ctx context.Context, part *multipart.Part, limit int64, files *[]*os.File) (dir, commit string, status int, msg string) {
	body := &http.Request{Header: http.Header(part.Header), Body: part}
	var archive *os.File
	if isZipUpload(body) {
		if _, status, msg := rt.spoolZip(body, limit, files); status != 0 {
			return "", "", status, msg
		}
		archive = (*files)[len(*files)-1]
	} else {
		f, err := spool.Create("compose-src")
		if errors.Is(err, spool.ErrQuota) {
			return "", "", http.StatusInsufficientStorage, "upload spool is full, retry shortly"
		}
		if err != nil {
			rt.logger.Error("api: compose upload: temp file failed", slog.String("error", err.Error()))
			return "", "", http.StatusInternalServerError, "internal error"
		}
		*files = append(*files, f)
		n, err := io.Copy(f, io.LimitReader(part, limit+1))
		if err != nil {
			return "", "", http.StatusBadRequest, "could not read the upload, try again"
		}
		if n > limit {
			return "", "", http.StatusRequestEntityTooLarge, fmt.Sprintf("upload is larger than the %d byte limit (%s)", limit, runtimesettings.KeyUploadMaxBytes)
		}
		archive = f
	}
	h := sha256.New()
	if _, err := archive.Seek(0, io.SeekStart); err == nil {
		_, err = io.Copy(h, archive)
		if err == nil {
			_, err = archive.Seek(0, io.SeekStart)
		}
		if err != nil {
			rt.logger.Error("api: compose upload: read spool failed", slog.String("error", err.Error()))
			return "", "", http.StatusInternalServerError, "internal error"
		}
	}
	dir, err := os.MkdirTemp("", composeUploadDirPrefix+"*")
	if err != nil {
		rt.logger.Error("api: compose upload: create directory failed", slog.String("error", err.Error()))
		return "", "", http.StatusInternalServerError, "internal error"
	}
	ectx, cancel := context.WithTimeout(ctx, rt.composeDeployTimeout(ctx))
	defer cancel()
	_, err = sourceupload.Extract(ectx, archive, dir, uploadLimits())
	switch {
	case ectx.Err() != nil:
		return dir, "", http.StatusRequestTimeout, "unpacking the project was canceled or took too long"
	case errors.Is(err, sourceupload.ErrTooLarge):
		return dir, "", http.StatusRequestEntityTooLarge, "the project is too large once unpacked: " + err.Error()
	case errors.Is(err, sourceupload.ErrUnsafeArchive):
		rt.logger.Warn("api: compose upload rejected", slog.String("error", err.Error()))
		return dir, "", http.StatusBadRequest, "archive rejected: " + err.Error()
	case err != nil:
		return dir, "", http.StatusBadRequest, "could not unpack the archive: it must be a zip or a gzip compressed tar with no repeated paths"
	}
	return dir, hex.EncodeToString(h.Sum(nil))[:40], 0, ""
}

// locateUploadCompose finds the project root and its compose file. An archive that wraps
// everything in one folder, as desktop zip tools do, is read from inside it.
func locateUploadCompose(dir, want string) (root, rel string, err error) {
	names := composeUploadFileNames
	if want != "" {
		names = []string{want}
	}
	find := func(base string) string {
		for _, n := range names {
			p := filepath.FromSlash(n)
			if !filepath.IsLocal(p) {
				continue
			}
			if st, err := os.Lstat(filepath.Join(base, p)); err == nil && st.Mode().IsRegular() { //nolint:gosec // p is IsLocal and the upload tree holds no links
				return n
			}
		}
		return ""
	}
	if n := find(dir); n != "" {
		return dir, n, nil
	}
	if entries, rerr := os.ReadDir(dir); rerr == nil && len(entries) == 1 && entries[0].IsDir() {
		inner := filepath.Join(dir, entries[0].Name())
		if n := find(inner); n != "" {
			return inner, n, nil
		}
	}
	return "", "", fmt.Errorf("no compose file in the upload, looked for %s", strings.Join(names, ", "))
}

// checkUploadedSource refuses env and key files with no way to opt out, then runs
// the secret scan over the whole project, because files outside a build context are inlined too.
func (rt *Router) checkUploadedSource(ctx context.Context, name, attemptID, root string) (int, string) {
	found, err := sourceupload.SecretFiles(root)
	if err != nil {
		rt.logger.Error("api: compose upload: check files failed", slog.String("error", err.Error()), slog.String("name", name))
		return http.StatusInternalServerError, "internal error"
	}
	if len(found) > 0 {
		more := ""
		if len(found) > maxNamedSecretFiles {
			more = fmt.Sprintf(" and %d more", len(found)-maxNamedSecretFiles)
			found = found[:maxNamedSecretFiles]
		}
		return http.StatusUnprocessableEntity, "the upload holds files that usually carry secrets: " + strings.Join(found, ", ") + more + "; leave them out and send values as variables"
	}
	if s, ok := rt.secretScan.(treeSecretScanner); ok {
		if err := s.BeforeDeploy(ctx, secretscan.Input{App: name, AttemptID: attemptID, Root: root}); err != nil {
			return http.StatusUnprocessableEntity, deployErrorMessage(err)
		}
	}
	return 0, ""
}

func relayRecorded(w http.ResponseWriter, rec *httptest.ResponseRecorder) {
	maps.Copy(w.Header(), rec.Header())
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

// runComposeUpload builds and applies up under the app lock as the caller, so every
// check of a pasted compose deploy applies unchanged. log may be nil.
func (rt *Router) runComposeUpload(w http.ResponseWriter, r *http.Request, name string, up composeUpload, log func(build.ProgressEvent)) {
	ctx := r.Context()
	fail := func(status int, msg string) { writeError(w, status, msg) }
	defer func() {
		if p := recover(); p != nil {
			rt.logger.Error("api: compose upload: deploy panicked", slog.String("name", name), slog.Any("panic", p))
			fail(http.StatusInternalServerError, "deploy panicked")
		}
	}()
	root, composePath, err := locateUploadCompose(up.dir, up.req.ComposePath)
	if err != nil {
		fail(http.StatusUnprocessableEntity, err.Error())
		return
	}
	timeout := rt.composeDeployTimeout(ctx)
	mu := composeGitLock(name)
	if err := rt.lockComposeDeploy(ctx, "", mu, timeout); err != nil {
		fail(http.StatusConflict, err.Error())
		return
	}
	defer mu.Unlock()
	if !rt.composeUploadGate(w, r, name) {
		return
	}
	members, err := rt.composeMembers(ctx, name)
	first := errors.Is(err, store.ErrServiceNotFound)
	if err != nil && !first {
		rt.internalError(w, "api: compose upload: list services failed", err, slog.String("name", name))
		return
	}
	attemptID := ""
	if first {
		// Checked before any build. No attempt row either: a refused first deploy must not
		// leave history under a name another team may take later.
		if err := rt.appNameCheck(ctx, name); errors.Is(err, errAppNameTaken) {
			fail(http.StatusConflict, msgNameUnavailable)
			return
		} else if err != nil {
			rt.internalError(w, "api: compose upload: check name failed", err, slog.String("name", name))
			return
		}
	} else {
		id, ok := rt.saveComposeAttempt(ctx, name, up.commit, store.DeployAttemptSourceUpload)
		if !ok {
			fail(http.StatusInternalServerError, "internal error")
			return
		}
		attemptID = id
	}
	finish := func(string, string) {}
	if attemptID != "" {
		defer rt.drainAfterFinish(context.Background(), attemptID)
		defer rt.ownAttempt(attemptID)()
		rt.cancels.Register(attemptID)
		defer rt.cancels.Release(attemptID)
		defer rt.reaper.setBound(attemptID, timeout)()
		settled := false
		finish = func(status, msg string) {
			if settled {
				return
			}
			settled = true
			if status == store.DeployAttemptStatusFailed && rt.finishCanceled(context.WithoutCancel(ctx), attemptID, errors.New(msg)) {
				return
			}
			rt.finishComposeAttempt(ctx, attemptID, status, msg)
		}
		defer finish(store.DeployAttemptStatusFailed, "the deploy did not finish")
	}
	fail = func(status int, msg string) {
		finish(store.DeployAttemptStatusFailed, msg)
		writeError(w, status, msg)
	}
	dctx, cancel := context.WithTimeout(rt.cancels.Bind(ctx, attemptID), timeout)
	defer cancel()
	if attemptID != "" {
		dctx = build.WithAttempt(dctx, attemptID)
	}
	if status, msg := rt.checkUploadedSource(dctx, name, attemptID, root); status != 0 {
		fail(status, msg)
		return
	}
	body, err := rt.readRepoComposeFile(dctx, root, composePath)
	if err == nil {
		err = checkRepoComposeRefs(body)
	}
	if err != nil {
		fail(http.StatusUnprocessableEntity, err.Error())
		return
	}
	vars, withheld, err := rt.composeBuildVars(r, name, members, up.req.Variables)
	if err != nil {
		rt.logger.Error("api: compose upload: build variables failed", slog.String("error", err.Error()), slog.String("name", name))
		fail(http.StatusInternalServerError, "internal error")
		return
	}
	built, status, msg := rt.buildRepoCompose(dctx, name, path.Clean(composePath), root, up.commit, body, members, vars, withheld, nil, log)
	if status != 0 {
		fail(status, msg)
		return
	}
	// A no-op for services the deploy saved; a refused deploy must not keep new image names.
	defer rt.releaseBuildClaims(ctx, built.claimed)
	// Past this point desired state changes, so neither a cancel nor a closed connection may cut it in half.
	if err := dctx.Err(); err != nil {
		fail(http.StatusConflict, "the deploy was canceled or ran out of time")
		return
	}
	gate := httptest.NewRecorder()
	gate.Header().Set(requestIDHeader, w.Header().Get(requestIDHeader))
	if !rt.composeUploadGate(gate, r, name) {
		finish(store.DeployAttemptStatusFailed, "compose deploy refused: "+importErrorText(gate.Body.Bytes()))
		relayRecorded(w, gate)
		return
	}
	if err := rt.cancels.Commit(attemptID); err != nil {
		fail(http.StatusConflict, err.Error())
		return
	}
	req := r.Clone(context.WithoutCancel(dctx))
	req.Body = http.NoBody
	rec := httptest.NewRecorder()
	rec.Header().Set(requestIDHeader, w.Header().Get(requestIDHeader))
	resp, ok := rt.deployComposeBody(rec, req, name, built.body, composeDeployOpts{
		source: store.ComposeRevisionSourceAPI, built: built.built, variables: up.req.Variables,
		policyOverride: policyOverrideFromQuery(r),
	})
	if !ok {
		state, reason := store.DeployAttemptStatusFailed, "compose deploy refused: "+importErrorText(rec.Body.Bytes())
		// A protected environment holds it as its own approval, so this run did not fail.
		if rec.Code == http.StatusAccepted {
			state, reason = store.DeployAttemptStatusCanceled, "held for approval, see the app's deploy approvals"
		}
		finish(state, reason)
		relayRecorded(w, rec)
		return
	}
	maps.Copy(w.Header(), rec.Header())
	if first {
		if id, saved := rt.saveComposeAttempt(req.Context(), name, up.commit, store.DeployAttemptSourceUpload); saved {
			rt.finishComposeAttempt(ctx, id, store.DeployAttemptStatusSucceeded, "")
		}
	}
	finish(store.DeployAttemptStatusSucceeded, "")
	rt.changes.Publish(changeCompose, name)
	rt.logger.Info("api: compose upload deployed", slog.String("name", name), slog.String("commit", up.commit), slog.Int("services", len(resp.Services)))
	writeJSON(w, http.StatusOK, resp)
}

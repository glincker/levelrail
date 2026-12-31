package api

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/mailcert"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/volumefiles"
)

// VolumeFileNode is what a node transport offers for browsing a named volume; the local node and agent transports both satisfy it.
type VolumeFileNode interface {
	VolumeList(ctx context.Context, volume, dir string, limit int) ([]volumefiles.Entry, bool, error)
	VolumeRead(ctx context.Context, volume, path string) (io.ReadCloser, error)
	VolumeWrite(ctx context.Context, volume, path string, content io.Reader, maxBytes int64) error
	VolumeRemove(ctx context.Context, volume, path string) error
}

type volumeFileListResource struct {
	Path      string              `json:"path"`
	Entries   []volumefiles.Entry `json:"entries"`
	Truncated bool                `json:"truncated"`
}

type volumeFileWriteResource struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type volumeFileRestoreRequest struct {
	BackupID string `json:"backup_id"`
	Path     string `json:"path"`
	// Overwrite must be set to replace a file that is already in the volume.
	Overwrite bool `json:"overwrite"`
}

// volumeFileTarget resolves the app's node and the Docker volume, writing the error response on failure.
func (rt *Router) volumeFileTarget(w http.ResponseWriter, r *http.Request) (VolumeFileNode, string, bool) {
	nodeRuntime, dockerVolume, ok := rt.volumeRuntime(w, r)
	if !ok {
		return nil, "", false
	}
	node, ok := nodeRuntime.(VolumeFileNode)
	if !ok {
		writeError(w, http.StatusNotImplemented, "the node holding this volume cannot browse volume files")
		return nil, "", false
	}
	return node, dockerVolume, true
}

// volumeRuntime resolves the runtime of the app's node and the Docker volume, writing the error response on failure.
func (rt *Router) volumeRuntime(w http.ResponseWriter, r *http.Request) (docker.Runtime, string, bool) {
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "volume files are not configured on this control plane")
		return nil, "", false
	}
	name, vol := r.PathValue("name"), r.PathValue("volume")
	dockerVolume, ok := rt.loadServiceVolume(w, r, name, vol, "api: volume files: load service failed")
	if !ok {
		return nil, "", false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: volume files: load app failed", err, slog.String("name", name))
		return nil, "", false
	}
	nodeRuntime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		rt.logger.Error("api: volume files: resolve node runtime failed", slog.String("error", err.Error()), slog.String("node_id", svc.NodeID))
		writeError(w, http.StatusBadGateway, "the node holding this volume is not currently reachable")
		return nil, "", false
	}
	return nodeRuntime, dockerVolume, true
}

const (
	msgVolumePathProtected = "this file holds the managed mail certificate or key and is not available through volume files, use mail cert status and mail cert upload instead"
	msgVolumePathSymlink   = "this path goes through a symbolic link in the mail config volume, which volume files do not follow there"
)

// volumeProtectedPaths returns the matcher for dockerVolume's protected files,
// or nil. Any mail template app counts, a superset of the instance mail app,
// so an ownership lookup error can never unprotect the key.
func (rt *Router) volumeProtectedPaths(ctx context.Context, dockerVolume string) (func(string) bool, error) {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range svcs {
		if s.TemplateID != mailcert.TemplateID {
			continue
		}
		if dv, ok := store.ServiceVolumeDockerName(s, mailcert.ConfigVolume); ok && dv == dockerVolume {
			return mailcert.IsProtectedPath, nil
		}
	}
	return nil, nil
}

// guardVolumePath writes a 403 and returns false when p is a protected file of
// the volume, or reaches anything through a symlink in a protected volume:
// reads and writes follow symlinks, so a link could point at the key.
func (rt *Router) guardVolumePath(w http.ResponseWriter, r *http.Request, node VolumeFileNode, dockerVolume, p string) bool {
	match, err := rt.volumeProtectedPaths(r.Context(), dockerVolume)
	if err != nil {
		rt.internalError(w, "api: volume files: protected path check failed", err, slog.String("name", r.PathValue("name")))
		return false
	}
	if match == nil {
		return true
	}
	rel, err := volumefiles.Clean(p)
	if err != nil || rel == "." {
		return true
	}
	if match(rel) {
		writeError(w, http.StatusForbidden, msgVolumePathProtected)
		return false
	}
	dir := "."
	for _, part := range strings.Split(rel, "/") {
		child := part
		if dir != "." {
			child = dir + "/" + part
		}
		entries, truncated, err := node.VolumeList(r.Context(), dockerVolume, dir, 0)
		if errors.Is(volumefiles.Classify(err), volumefiles.ErrNotFound) {
			return true
		}
		if err != nil {
			rt.writeVolumeFileError(w, "api: volume files: protected path check failed", err, slog.String("name", r.PathValue("name")))
			return false
		}
		found := false
		for _, e := range entries {
			if e.Path != child && e.Name != part {
				continue
			}
			if e.Type == "symlink" {
				writeError(w, http.StatusForbidden, msgVolumePathSymlink)
				return false
			}
			found = true
		}
		if !found {
			if truncated {
				writeError(w, http.StatusForbidden, msgVolumePathSymlink)
				return false
			}
			return true
		}
		dir = child
	}
	return true
}

// writeVolumeFileError writes the mapped error and returns the status it wrote.
func (rt *Router) writeVolumeFileError(w http.ResponseWriter, msg string, err error, attrs ...slog.Attr) int {
	e := volumefiles.Classify(err)
	status := volumeFileStatus(e)
	if status == http.StatusInternalServerError {
		rt.internalError(w, msg, err, attrs...)
		return status
	}
	writeError(w, status, volumeFileMessage(e))
	return status
}

func volumeFileStatus(e error) int {
	switch {
	case errors.Is(e, volumefiles.ErrPathEscapes), errors.Is(e, volumefiles.ErrIsDirectory), errors.Is(e, volumefiles.ErrNotRegular):
		return http.StatusBadRequest
	case errors.Is(e, volumefiles.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(e, volumefiles.ErrTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(e, volumefiles.ErrWindowsNode), errors.Is(e, volumefiles.ErrNoHostAccess):
		return http.StatusNotImplemented
	}
	return http.StatusInternalServerError
}

func volumeFileMessage(e error) string {
	switch {
	case errors.Is(e, volumefiles.ErrPathEscapes):
		return "path is outside the volume"
	case errors.Is(e, volumefiles.ErrNotFound):
		return "no such file in this volume"
	case errors.Is(e, volumefiles.ErrIsDirectory):
		return "path is a directory"
	case errors.Is(e, volumefiles.ErrNotRegular):
		return "path is not a regular file"
	case errors.Is(e, volumefiles.ErrWindowsNode):
		return "volume files are not supported on Windows nodes yet, because volumes live inside the Docker Desktop VM"
	case errors.Is(e, volumefiles.ErrNoHostAccess):
		return "the server cannot read this volume's folder on the host, for example under Docker Desktop, where volumes live inside its VM"
	}
	return "file exceeds the upload limit"
}

// withReadSensitive also demands read:sensitive: an edit can overwrite or expose file contents.
func (rt *Router) withReadSensitive(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !rt.callerHasAbility(r, AbilityReadSensitive) {
			writeError(w, http.StatusForbidden, "this action also needs the read:sensitive ability")
			return
		}
		next(w, r)
	}
}

func (rt *Router) auditVolumeFile(r *http.Request, action, app, volume, filePath string, status int) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: volume file audit id failed", slog.String("error", err.Error()))
		return
	}
	ability := AbilityWrite
	if action == http.MethodGet {
		ability = AbilityReadSensitive
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: ability, Method: action, Path: "/api/v1/apps/" + app + "/volumes/" + volume + "/files#" + filePath, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: volume file audit save failed", slog.String("error", err.Error()), slog.String("app", app))
	}
}

// handleListVolumeFiles handles GET /api/v1/apps/{name}/volumes/{volume}/files.
func (rt *Router) handleListVolumeFiles(w http.ResponseWriter, r *http.Request) {
	node, dockerVolume, ok := rt.volumeFileTarget(w, r)
	if !ok {
		return
	}
	dir := r.URL.Query().Get("path")
	limit := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if _, err := fmt.Sscanf(v, "%d", &limit); err != nil || limit < 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
	}
	entries, truncated, err := node.VolumeList(r.Context(), dockerVolume, dir, rt.volumeListCap(r.Context(), limit))
	if err != nil {
		rt.writeVolumeFileError(w, "api: list volume files failed", err, slog.String("name", r.PathValue("name")))
		return
	}
	if entries == nil {
		entries = []volumefiles.Entry{}
	}
	writeJSON(w, http.StatusOK, volumeFileListResource{Path: dir, Entries: entries, Truncated: truncated})
}

// handleDownloadVolumeFile handles GET /api/v1/apps/{name}/volumes/{volume}/files/content.
func (rt *Router) handleDownloadVolumeFile(w http.ResponseWriter, r *http.Request) {
	node, dockerVolume, ok := rt.volumeFileTarget(w, r)
	if !ok {
		return
	}
	p := r.URL.Query().Get("path")
	if format := r.URL.Query().Get("archive"); format != "" {
		rt.downloadVolumeFolder(w, r, node, dockerVolume, p, format)
		return
	}
	if p == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	if !rt.guardVolumePath(w, r, node, dockerVolume, p) {
		return
	}
	rc, err := node.VolumeRead(r.Context(), dockerVolume, p)
	if err != nil {
		st := rt.writeVolumeFileError(w, "api: download volume file failed", err, slog.String("name", r.PathValue("name")))
		rt.auditVolumeFile(r, http.MethodGet, r.PathValue("name"), r.PathValue("volume"), p, st)
		return
	}
	defer func() { _ = rc.Close() }()
	rt.auditVolumeFile(r, http.MethodGet, r.PathValue("name"), r.PathValue("volume"), p, http.StatusOK)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(p)}))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, rc); err != nil {
		rt.logger.Error("api: download volume file: stream failed", slog.String("error", err.Error()), slog.String("name", r.PathValue("name")))
	}
}

// handlePutVolumeFile handles PUT /api/v1/apps/{name}/volumes/{volume}/files/content with the raw file as the body.
func (rt *Router) handlePutVolumeFile(w http.ResponseWriter, r *http.Request) {
	if rt.refuseIfProtectedEnvironment(w, r, r.PathValue("name"), hintVolumeDataProtected) {
		return
	}
	node, dockerVolume, ok := rt.volumeFileTarget(w, r)
	if !ok {
		return
	}
	p := r.URL.Query().Get("path")
	if p == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	if !rt.guardVolumePath(w, r, node, dockerVolume, p) {
		return
	}
	limit := rt.volumeUploadCap(r.Context())
	if r.ContentLength > limit {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("file exceeds the %d MB upload limit", limit>>20))
		return
	}
	rt.extendUploadDeadline(w, r)
	cr := &countingReader{r: http.MaxBytesReader(w, r.Body, limit+1)}
	if err := node.VolumeWrite(r.Context(), dockerVolume, p, cr, limit); err != nil {
		st := rt.writeVolumeFileError(w, "api: upload volume file failed", err, slog.String("name", r.PathValue("name")))
		rt.auditVolumeFile(r, http.MethodPut, r.PathValue("name"), r.PathValue("volume"), p, st)
		return
	}
	rt.auditVolumeFile(r, http.MethodPut, r.PathValue("name"), r.PathValue("volume"), p, http.StatusOK)
	writeJSON(w, http.StatusOK, volumeFileWriteResource{Path: p, Size: cr.n})
}

// handleDeleteVolumeFile handles DELETE /api/v1/apps/{name}/volumes/{volume}/files/content: one file, never a directory.
func (rt *Router) handleDeleteVolumeFile(w http.ResponseWriter, r *http.Request) {
	if rt.refuseIfProtectedEnvironment(w, r, r.PathValue("name"), hintVolumeDataProtected) {
		return
	}
	node, dockerVolume, ok := rt.volumeFileTarget(w, r)
	if !ok {
		return
	}
	p := r.URL.Query().Get("path")
	if p == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	if !rt.guardVolumePath(w, r, node, dockerVolume, p) {
		return
	}
	if err := node.VolumeRemove(r.Context(), dockerVolume, p); err != nil {
		st := rt.writeVolumeFileError(w, "api: delete volume file failed", err, slog.String("name", r.PathValue("name")))
		rt.auditVolumeFile(r, http.MethodDelete, r.PathValue("name"), r.PathValue("volume"), p, st)
		return
	}
	rt.auditVolumeFile(r, http.MethodDelete, r.PathValue("name"), r.PathValue("volume"), p, http.StatusOK)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// handleRestoreVolumeFile handles POST /api/v1/apps/{name}/volumes/{volume}/files/restore: one file copied out of a succeeded backup.
func (rt *Router) handleRestoreVolumeFile(w http.ResponseWriter, r *http.Request) {
	if rt.refuseIfProtectedEnvironment(w, r, r.PathValue("name"), hintVolumeDataProtected) || rt.refuseIfProtected(w, r, r.PathValue("name")) {
		return
	}
	if rt.backupDownloader == nil || rt.backupHistory == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return
	}
	node, dockerVolume, ok := rt.volumeFileTarget(w, r)
	if !ok {
		return
	}
	var req volumeFileRestoreRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.BackupID == "" || req.Path == "" {
		writeError(w, http.StatusBadRequest, "backup_id and path are required")
		return
	}
	name, vol := r.PathValue("name"), r.PathValue("volume")
	h, ok := rt.loadVolumeBackupHistory(w, r, name, vol, req.BackupID, "api: restore volume file: load backup failed")
	if !ok {
		return
	}
	if h.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, fmt.Sprintf("backup %q has status %q, only a succeeded backup can be restored from", req.BackupID, h.Status))
		return
	}
	if err := backup.RefuseEmptyBackup(h); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	rel, err := volumefiles.Clean(req.Path)
	if err != nil || rel == "." {
		writeError(w, http.StatusBadRequest, "path is outside the volume")
		return
	}
	if !rt.guardVolumePath(w, r, node, dockerVolume, rel) {
		return
	}
	if !req.Overwrite {
		exists, err := volumePathExists(r.Context(), node, dockerVolume, rel)
		if err != nil {
			rt.writeVolumeFileError(w, "api: restore volume file: check target failed", err, slog.String("name", name))
			return
		}
		if exists {
			writeError(w, http.StatusConflict, msgVolumeFileExists)
			return
		}
	}
	stream, err := rt.backupDownloader.Download(r.Context(), req.BackupID)
	if err != nil {
		rt.internalError(w, "api: restore volume file: download backup failed", err, slog.String("backup_id", req.BackupID))
		return
	}
	defer func() { _ = stream.Close() }()
	entry, err := tarEntry(stream, rel)
	if errors.Is(err, errTarEntryMissing) {
		writeError(w, http.StatusNotFound, "that file is not in this backup")
		return
	}
	if err != nil {
		rt.internalError(w, "api: restore volume file: read backup failed", err, slog.String("backup_id", req.BackupID))
		return
	}
	limit := rt.volumeUploadCap(r.Context())
	cr := &countingReader{r: entry}
	if err := node.VolumeWrite(r.Context(), dockerVolume, rel, cr, limit); err != nil {
		st := rt.writeVolumeFileError(w, "api: restore volume file failed", err, slog.String("name", name))
		rt.auditVolumeFile(r, "RESTORE", name, vol, rel, st)
		return
	}
	rt.auditVolumeFile(r, "RESTORE", name, vol, rel, http.StatusOK)
	writeJSON(w, http.StatusOK, volumeFileWriteResource{Path: rel, Size: cr.n})
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

var errTarEntryMissing = errors.New("api: file not found in backup archive")

// tarEntry returns a reader positioned on the regular file rel inside a volume archive.
func tarEntry(r io.Reader, rel string) (io.Reader, error) {
	tr, err := volumeArchive(r)
	if err != nil {
		return nil, err
	}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, errTarEntryMissing
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if archiveName(hdr.Name) == rel {
			return tr, nil
		}
	}
}

// volumeUploadCap reads the live setting so a changed cap applies to the next upload.
func (rt *Router) volumeUploadCap(ctx context.Context) int64 {
	return int64(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyVolumeFileMaxUploadMB)) << 20
}

// volumeListCap clamps a requested listing size to the live setting.
func (rt *Router) volumeListCap(ctx context.Context, requested int) int {
	limit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyVolumeFileListLimit)
	if requested > 0 && requested < limit {
		return requested
	}
	return limit
}

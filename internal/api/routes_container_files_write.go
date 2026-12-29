package api

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	defaultContainerFilesUploadMB = 100
	defaultContainerFilesUploads  = 2
	containerFilesCommandOutput   = 4 << 10
)

// Directories whose loss breaks the container; they are never deleted.
var containerProtectedDirs = map[string]bool{
	"/": true, "/bin": true, "/boot": true, "/dev": true, "/etc": true, "/lib": true, "/lib32": true, "/lib64": true,
	"/libx32": true, "/proc": true, "/run": true, "/sbin": true, "/sys": true, "/usr": true, "/var": true,
	"/root": true, "/usr/bin": true, "/usr/sbin": true, "/usr/lib": true, "/usr/lib64": true, "/usr/local/bin": true, "/var/lib": true,
}

// containerUploadGate counts the uploads a router is spooling or copying right now.
type containerUploadGate struct{ n atomic.Int32 }

func (g *containerUploadGate) acquire(limit int64) (func(), bool) {
	// ref: 93c86e297d06
	if int64(g.n.Add(1)) > limit {
		g.n.Add(-1)
		return nil, false
	}
	return func() { g.n.Add(-1) }, true
}

type containerCommandRunner interface {
	Exec(ctx context.Context, containerID string, cmd []string) (io.ReadCloser, error)
}

type containerFileChange struct {
	Path string `json:"path"`
	Size int64  `json:"size,omitempty"`
}

// containerPathProtected also refuses a recursive delete one or two levels under /usr.
func containerPathProtected(p string, recursive bool) bool {
	if rel, ok := strings.CutPrefix(p, "/usr/"); ok && recursive && strings.Count(rel, "/") <= 1 {
		return true
	}
	if containerProtectedDirs[p] {
		return true
	}
	for _, kernel := range []string{"/proc/", "/sys/", "/dev/"} {
		if strings.HasPrefix(p, kernel) {
			return true
		}
	}
	return false
}

// statContainerPath returns the stat of p and, for a file or folder, its tar header (owner and mode).
func statContainerPath(ctx context.Context, ar docker.ArchiveRuntime, id, p string) (docker.PathStat, *tar.Header, error) {
	rc, st, err := ar.CopyFromContainer(ctx, id, p, containerFilesTarOverhead)
	if err != nil {
		return docker.PathStat{}, nil, err
	}
	defer func() { _ = rc.Close() }()
	if !st.Mode.IsRegular() && !st.Mode.IsDir() {
		return st, nil, nil
	}
	h, err := tar.NewReader(rc).Next()
	if err != nil {
		return docker.PathStat{}, nil, fmt.Errorf("read path header: %w", err)
	}
	return st, h, nil
}

// auditContainerChange writes the detailed row when the handler returns, whatever the outcome.
// Fields the handler adds to detail before then are included.
func (rt *Router) auditContainerChange(w http.ResponseWriter, r *http.Request, action string) (*statusRecorder, map[string]any, func()) {
	p := r.URL.Query().Get("path")
	if len(p) > containerFilesMaxPathLen {
		p = p[:containerFilesMaxPathLen]
	}
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	detail := map[string]any{"path": p}
	return rec, detail, func() {
		detail["status"] = rec.status
		rt.auditContainerFile(r, action, rec.status, detail)
	}
}

func isArchiveNotFound(err error) bool {
	return errors.Is(err, docker.ErrArchivePathNotFound) || strings.Contains(err.Error(), docker.ErrArchivePathNotFound.Error())
}

// handleContainerFilesWrite creates or replaces one file from the raw request body,
// keeping the mode and owner of a file that already exists.
func (rt *Router) handleContainerFilesWrite(rw http.ResponseWriter, r *http.Request) {
	w, detail, done := rt.auditContainerChange(rw, r, "app.container_file.write")
	defer done()
	ar, id, p, ok := rt.containerFilesTarget(w, r)
	if !ok {
		return
	}
	if p == "/" {
		writeError(w, http.StatusBadRequest, "path must name a file")
		return
	}
	limit := rt.containerFilesMB(r, runtimesettings.KeyContainerFilesUploadMaxMB, defaultContainerFilesUploadMB) << 20
	release, ok := rt.containerUploads.acquire(rt.containerFilesMB(r, runtimesettings.KeyContainerFilesUploadConcurrency, defaultContainerFilesUploads))
	if !ok {
		writeError(w, http.StatusTooManyRequests, "too many uploads are running, try again shortly")
		return
	}
	defer release()
	// The body is received in full first, so a dropped client never leaves a half written file.
	body, size, ok := rt.spoolContainerUpload(w, r, limit)
	if !ok {
		return
	}
	defer func() {
		_ = body.Close()
		_ = os.Remove(body.Name())
	}()
	ctx, cancel := context.WithTimeout(r.Context(), containerFilesCopyTimeout)
	defer cancel()

	hdr, ok := rt.containerWriteHeader(ctx, w, r, ar, id, p)
	if !ok {
		return
	}
	hdr.Size = size
	detail["size"] = size
	pr, pw := io.Pipe()
	go func() { _ = pw.CloseWithError(writeSingleFileTar(pw, hdr, body)) }()
	err := ar.CopyToContainer(ctx, id, path.Dir(p), pr, 0)
	_ = pr.Close()
	if err != nil {
		if strings.Contains(err.Error(), "read-only") {
			writeError(w, http.StatusConflict, "the container filesystem is read-only at this path")
			return
		}
		rt.writeContainerFilesErr(w, err, r.PathValue("name"))
		return
	}
	writeJSON(w, http.StatusOK, containerFileChange{Path: p, Size: size})
}

func (rt *Router) spoolContainerUpload(w http.ResponseWriter, r *http.Request, limit int64) (*os.File, int64, bool) {
	tooLarge := fmt.Sprintf("file is larger than the %d MB upload limit", limit>>20)
	if r.ContentLength > limit {
		writeError(w, http.StatusRequestEntityTooLarge, tooLarge)
		return nil, 0, false
	}
	need := r.ContentLength
	if need < 0 {
		need = limit
	}
	if info, err := diskfree.Stat(os.TempDir()); err == nil && info.Free < need {
		writeError(w, http.StatusInsufficientStorage, "not enough free disk space on the control plane for this upload")
		return nil, 0, false
	}
	f, err := os.CreateTemp("", "container-upload-*")
	if err != nil {
		rt.internalError(w, "api: container file upload: temp file failed", err)
		return nil, 0, false
	}
	rt.extendUploadDeadline(w, r)
	size, err := io.Copy(f, http.MaxBytesReader(w, r.Body, limit))
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err == nil {
		return f, size, true
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeError(w, http.StatusRequestEntityTooLarge, tooLarge)
		return nil, 0, false
	}
	rt.logger.Warn("api: container file upload: read body failed", slog.String("error", err.Error()))
	writeError(w, http.StatusBadRequest, "could not read the upload")
	return nil, 0, false
}

// containerWriteHeader refuses targets that are not a regular file (or a new name in an
// existing folder) and returns the tar header to write.
func (rt *Router) containerWriteHeader(ctx context.Context, w http.ResponseWriter, r *http.Request, ar docker.ArchiveRuntime, id, p string) (*tar.Header, bool) {
	hdr := &tar.Header{Name: path.Base(p), Typeflag: tar.TypeReg, Mode: 0o644, ModTime: time.Now()}
	st, existing, err := statContainerPath(ctx, ar, id, p)
	switch {
	case err == nil && st.Mode.IsRegular():
		hdr.Mode, hdr.Uid, hdr.Gid = existing.Mode&0o777, existing.Uid, existing.Gid
		return hdr, true
	case err == nil && st.Mode&os.ModeSymlink != 0:
		writeError(w, http.StatusBadRequest, "path is a symlink, edit the file it points to")
		return nil, false
	case err == nil:
		writeError(w, http.StatusBadRequest, "path is not a regular file")
		return nil, false
	case !isArchiveNotFound(err):
		rt.writeContainerFilesErr(w, err, r.PathValue("name"))
		return nil, false
	}
	parent, dirHeader, err := statContainerPath(ctx, ar, id, path.Dir(p))
	if err != nil {
		rt.writeContainerFilesErr(w, err, r.PathValue("name"))
		return nil, false
	}
	if parent.Mode.IsRegular() {
		writeError(w, http.StatusBadRequest, "the parent of this path is not a folder")
		return nil, false
	}
	// A new file belongs to the folder's owner, so an app that is not root can edit it.
	if dirHeader != nil && dirHeader.Typeflag == tar.TypeDir {
		hdr.Uid, hdr.Gid = dirHeader.Uid, dirHeader.Gid
	}
	return hdr, true
}

func writeSingleFileTar(w io.Writer, hdr *tar.Header, body io.Reader) error {
	tw := tar.NewWriter(w)
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if _, err := io.Copy(tw, body); err != nil {
		return err
	}
	return tw.Close()
}

// handleContainerFilesMkdir creates a folder, and any missing parents, in the running container.
func (rt *Router) handleContainerFilesMkdir(rw http.ResponseWriter, r *http.Request) {
	w, _, done := rt.auditContainerChange(rw, r, "app.container_file.mkdir")
	defer done()
	ar, id, p, ok := rt.containerFilesTarget(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), containerFilesCopyTimeout)
	defer cancel()
	if _, ok := rt.runContainerFileCommand(ctx, w, r, ar, id, "mkdir", "-p", "--", p); !ok {
		return
	}
	writeJSON(w, http.StatusOK, containerFileChange{Path: p})
}

// handleContainerFilesDelete removes a file or an empty folder, or a whole folder with
// recursive=true. System directories are always refused.
func (rt *Router) handleContainerFilesDelete(rw http.ResponseWriter, r *http.Request) {
	w, detail, done := rt.auditContainerChange(rw, r, "app.container_file.delete")
	defer done()
	recursive := r.URL.Query().Get("recursive") == "true"
	detail["recursive"] = recursive
	ar, id, p, ok := rt.containerFilesTarget(w, r)
	if !ok {
		return
	}
	if containerPathProtected(p, recursive) {
		writeError(w, http.StatusBadRequest, "refusing to delete a system directory")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), containerFilesCopyTimeout)
	defer cancel()

	st, _, err := statContainerPath(ctx, ar, id, p)
	if err != nil {
		rt.writeContainerFilesErr(w, err, r.PathValue("name"))
		return
	}
	detail["size"] = st.Size
	argv := []string{"rm", "-f", "--", p}
	switch {
	case recursive:
		// A symlinked parent could lead back into a system directory, so check the real location.
		parent, ok := rt.runContainerFileCommand(ctx, w, r, ar, id, "readlink", "-f", path.Dir(p))
		if !ok {
			return
		}
		resolved := strings.TrimSuffix(parent, "\n")
		// rm gets the resolved path, so the check and the delete act on the same place.
		target := path.Join(resolved, path.Base(p))
		if !path.IsAbs(resolved) || containerPathProtected(target, true) {
			writeError(w, http.StatusBadRequest, "refusing to delete a system directory")
			return
		}
		detail["resolved"] = target
		argv = []string{"rm", "-rf", "--", target}
	case st.Mode.IsDir():
		argv = []string{"rmdir", "--", p}
	}
	if _, ok := rt.runContainerFileCommand(ctx, w, r, ar, id, argv...); !ok {
		return
	}
	writeJSON(w, http.StatusOK, containerFileChange{Path: p})
}

// runContainerFileCommand runs argv (never through a shell) and writes the error response itself.
func (rt *Router) runContainerFileCommand(ctx context.Context, w http.ResponseWriter, r *http.Request, ar docker.ArchiveRuntime, id string, argv ...string) (string, bool) {
	runner, ok := ar.(containerCommandRunner)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this app's node cannot run file commands")
		return "", false
	}
	out, err := runContainerCommand(ctx, runner, id, argv)
	if err == nil {
		return out, true
	}
	var exitErr *docker.ExecExitError
	if !errors.As(err, &exitErr) {
		rt.internalError(w, "api: container file command failed", err, slog.String("name", r.PathValue("name")))
		return "", false
	}
	reason := strings.TrimSpace(exitErr.Stderr)
	switch {
	case strings.Contains(reason, "not empty"):
		reason = "folder is not empty, delete it recursively"
	case reason == "":
		reason = fmt.Sprintf("the container could not run %s (exit code %d)", argv[0], exitErr.ExitCode)
	}
	writeError(w, http.StatusConflict, reason)
	return "", false
}

func runContainerCommand(ctx context.Context, runner containerCommandRunner, id string, argv []string) (string, error) {
	rc, err := runner.Exec(ctx, id, argv)
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(io.LimitReader(rc, containerFilesCommandOutput))
	if err == nil {
		// The exit status arrives as the error after the last byte.
		_, err = io.Copy(io.Discard, rc)
	}
	return string(out), err
}

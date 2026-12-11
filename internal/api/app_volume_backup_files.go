package api

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/volumefiles"
)

const msgVolumeFileExists = "that file already exists in the volume, set overwrite to replace it"

const msgBackupBrowseTimeout = "reading the backup took too long, raise backups.browse_timeout for large backups"

var backupBrowsing atomic.Int32

func acquireBackupBrowse(limit int) bool {
	if int(backupBrowsing.Add(1)) <= limit {
		return true
	}
	backupBrowsing.Add(-1)
	return false
}

// ctxReader stops a read loop once ctx ends, for streams that do not watch it themselves.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// handleListVolumeBackupFiles handles GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/files: one directory of a succeeded backup.
// With archive=tar.gz it streams that directory and everything under it instead.
func (rt *Router) handleListVolumeBackupFiles(w http.ResponseWriter, r *http.Request) {
	if rt.backupDownloader == nil || rt.backupHistory == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return
	}
	name, vol, historyID := r.PathValue("name"), r.PathValue("volume"), r.PathValue("historyId")
	dockerVolume, ok := rt.loadServiceVolume(w, r, name, vol, "api: list backup files: load service failed")
	if !ok {
		return
	}
	h, ok := rt.loadVolumeBackupHistory(w, r, name, vol, historyID, "api: list backup files: load backup failed")
	if !ok {
		return
	}
	if h.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, "only a succeeded backup can be browsed")
		return
	}
	dir, err := volumefiles.Clean(r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "path is outside the volume")
		return
	}
	archive := r.URL.Query().Get("archive")
	if archive != "" && archive != "tar.gz" {
		writeError(w, http.StatusBadRequest, "archive must be tar.gz")
		return
	}
	// A listing streams the whole archive, so both the number running and their duration are bounded.
	if !acquireBackupBrowse(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyBackupBrowseMaxConcurrent)) {
		writeError(w, http.StatusTooManyRequests, "too many backup folder listings are running, try again shortly")
		return
	}
	defer backupBrowsing.Add(-1)
	ctx, cancel := context.WithTimeout(r.Context(), rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyBackupBrowseTimeout))
	defer cancel()
	stream, err := rt.backupDownloader.Download(ctx, historyID)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		writeError(w, http.StatusGatewayTimeout, msgBackupBrowseTimeout)
		return
	}
	if err != nil {
		rt.internalError(w, "api: list backup files: download backup failed", err, slog.String("backup_id", historyID))
		return
	}
	defer func() { _ = stream.Close() }()
	if archive != "" {
		rt.streamBackupFolder(ctx, w, r, ctxReader{ctx, stream}, dir, dockerVolume)
		return
	}
	entries, truncated, err := archiveDir(ctxReader{ctx, stream}, dir, volumefiles.EffectiveLimit(0))
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		writeError(w, http.StatusGatewayTimeout, msgBackupBrowseTimeout)
		return
	}
	if errors.Is(err, errTarEntryMissing) {
		writeError(w, http.StatusNotFound, "that folder is not in this backup")
		return
	}
	if err != nil {
		rt.internalError(w, "api: list backup files: read backup failed", err, slog.String("backup_id", historyID))
		return
	}
	writeJSON(w, http.StatusOK, volumeFileListResource{Path: r.URL.Query().Get("path"), Entries: entries, Truncated: truncated})
}

var errFolderTooLarge = errors.New("api: backup folder is over the download limit")

const msgFolderTooLarge = "that folder is larger than the download limit, raise backups.folder_download_max_mb or download a smaller folder"

// streamBackupFolder writes dir as a tar.gz. A failure after the first byte aborts
// the connection, so a partial archive never looks like a finished download.
func (rt *Router) streamBackupFolder(ctx context.Context, w http.ResponseWriter, r *http.Request, src io.Reader, dir, dockerVolume string) {
	name, vol := r.PathValue("name"), r.PathValue("volume")
	skip, err := rt.volumeProtectedPaths(ctx, dockerVolume)
	if err != nil {
		rt.internalError(w, "api: download backup folder: protected path check failed", err, slog.String("name", name))
		return
	}
	root := vol
	if dir != "." {
		root = path.Base(dir)
	}
	started := false
	start := func() {
		started = true
		rt.auditVolumeFile(r, http.MethodGet, name, vol, dir, http.StatusOK)
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": root + ".tar.gz"}))
		w.WriteHeader(http.StatusOK)
	}
	maxBytes := int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyBackupFolderDownloadMaxMB)) << 20
	err = writeBackupFolder(w, src, dir, root, maxBytes, skip, start)
	if err == nil {
		return
	}
	if started {
		rt.logger.Warn("api: download backup folder: stream aborted", slog.String("error", err.Error()), slog.String("name", name))
		panic(http.ErrAbortHandler)
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, msgBackupBrowseTimeout)
	case errors.Is(err, errTarEntryMissing):
		writeError(w, http.StatusNotFound, "that folder is not in this backup")
	case errors.Is(err, errFolderTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, msgFolderTooLarge)
	default:
		rt.internalError(w, "api: download backup folder: read backup failed", err, slog.String("name", name))
	}
}

// writeBackupFolder copies the files and folders under dir into a new tar.gz rooted at root.
// Symlinks and devices are left out, so extracting it cannot write outside root.
func writeBackupFolder(w io.Writer, src io.Reader, dir, root string, maxBytes int64, skip func(string) bool, start func()) error {
	tr, err := volumeArchive(src)
	if err != nil {
		return err
	}
	prefix := ""
	if dir != "." {
		prefix = dir + "/"
	}
	var gz *gzip.Writer
	var tw *tar.Writer
	open := func() {
		if tw == nil {
			start()
			gz = gzip.NewWriter(w)
			tw = tar.NewWriter(gz)
		}
	}
	found, total := dir == ".", int64(0)
	written := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		full := archiveName(hdr.Name)
		rel, under := strings.CutPrefix(full, prefix)
		if full == dir && hdr.Typeflag == tar.TypeDir {
			rel, under = "", true
		}
		// A backslash is a separator on Windows, where "..\" would climb out.
		if !under || full == "" || (strings.Contains(rel, `\`) && strings.Contains(rel, "..")) || (skip != nil && skip(full)) {
			continue
		}
		out := &tar.Header{Name: path.Join(root, rel), Typeflag: hdr.Typeflag, Mode: hdr.Mode & 0o777, ModTime: hdr.ModTime}
		switch hdr.Typeflag {
		case tar.TypeDir:
			out.Name += "/"
		case tar.TypeReg:
			if total += hdr.Size; total > maxBytes {
				return errFolderTooLarge
			}
			out.Size = hdr.Size
		case tar.TypeLink:
			target, ok := strings.CutPrefix(archiveName(hdr.Linkname), prefix)
			if !ok || !written[target] {
				continue
			}
			out.Linkname = path.Join(root, target)
		default:
			continue
		}
		found = true
		open()
		if err := tw.WriteHeader(out); err != nil {
			return err
		}
		if out.Size > 0 {
			if _, err := io.CopyN(tw, tr, out.Size); err != nil {
				return err
			}
		}
		written[rel] = true
	}
	if !found {
		return errTarEntryMissing
	}
	open()
	return errors.Join(tw.Close(), gz.Close())
}

// volumeArchive opens a volume backup tar, gzipped or not.
func volumeArchive(r io.Reader) (*tar.Reader, error) {
	br := bufio.NewReader(r)
	if magic, err := br.Peek(2); err == nil && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, gerr := gzip.NewReader(br)
		if gerr != nil {
			return nil, gerr
		}
		return tar.NewReader(gz), nil
	}
	return tar.NewReader(br), nil
}

// archiveName rebases a tar entry name on the volume root, so no entry can point outside it.
func archiveName(name string) string {
	return strings.TrimPrefix(path.Clean("/"+name), "/")
}

// archiveDir lists the immediate files and folders of dir ("." is the root).
func archiveDir(r io.Reader, dir string, limit int) ([]volumefiles.Entry, bool, error) {
	tr, err := volumeArchive(r)
	if err != nil {
		return nil, false, err
	}
	prefix := ""
	if dir != "." {
		prefix = dir + "/"
	}
	found, truncated := dir == ".", false
	byName := map[string]volumefiles.Entry{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, err
		}
		full := archiveName(hdr.Name)
		if full == dir && hdr.Typeflag == tar.TypeDir {
			found = true
		}
		rest, under := strings.CutPrefix(full, prefix)
		if !under || rest == "" {
			continue
		}
		found = true
		child, deeper, nested := strings.Cut(rest, "/")
		isDir := (nested && deeper != "") || hdr.Typeflag == tar.TypeDir
		if !isDir && hdr.Typeflag != tar.TypeReg {
			continue
		}
		if _, seen := byName[child]; seen && nested {
			continue
		}
		if _, seen := byName[child]; !seen && limit > 0 && len(byName) >= limit {
			truncated = true
			continue
		}
		e := volumefiles.Entry{Name: child, Path: prefix + child, Type: "dir"}
		if !nested {
			info := hdr.FileInfo()
			e.Mode, e.ModTime = info.Mode().Perm().String(), hdr.ModTime.UTC().Format(time.RFC3339)
			if !isDir {
				e.Type, e.Size = "file", hdr.Size
			}
		}
		byName[child] = e
	}
	if !found {
		return nil, false, errTarEntryMissing
	}
	out := make([]volumefiles.Entry, 0, len(byName))
	for _, e := range byName {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b volumefiles.Entry) int {
		if (a.Type == "dir") != (b.Type == "dir") {
			if a.Type == "dir" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, truncated, nil
}

// volumePathExists reports whether anything, a symlink included, sits at rel.
// A truncated listing counts as existing so the check fails closed.
func volumePathExists(ctx context.Context, node VolumeFileNode, volume, rel string) (bool, error) {
	entries, truncated, err := node.VolumeList(ctx, volume, path.Dir(rel), 0)
	if errors.Is(volumefiles.Classify(err), volumefiles.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	base := path.Base(rel)
	for _, e := range entries {
		if e.Name == base {
			return true, nil
		}
	}
	return truncated, nil
}

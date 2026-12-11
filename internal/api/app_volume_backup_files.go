package api

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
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
func (rt *Router) handleListVolumeBackupFiles(w http.ResponseWriter, r *http.Request) {
	if rt.backupDownloader == nil || rt.backupHistory == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return
	}
	name, vol, historyID := r.PathValue("name"), r.PathValue("volume"), r.PathValue("historyId")
	if _, ok := rt.loadServiceVolume(w, r, name, vol, "api: list backup files: load service failed"); !ok {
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

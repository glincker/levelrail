package api

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/volumefiles"
)

const (
	archiveTarGz = "tar.gz"
	// maxVolumeListing is the largest listing volumefiles.EffectiveLimit allows.
	maxVolumeListing = 10000
)

var (
	errVolumeFolderTooLarge  = errors.New("the folder is over the folder download size limit, use a volume backup instead")
	errVolumeFolderTooMany   = errors.New("the folder has more entries than the folder download limit, use a volume backup instead")
	errVolumeFolderTruncated = errors.New("a folder listing was cut off, so the download would be partial, use a volume backup instead")
	errVolumeFolderProtected = errors.New(msgVolumePathProtected)
)

// downloadVolumeFolder streams a live volume folder as tar.gz. The whole tree is
// listed and checked first, so a cap or a cut listing fails before any byte is sent.
func (rt *Router) downloadVolumeFolder(w http.ResponseWriter, r *http.Request, node VolumeFileNode, dockerVolume, p, format string) {
	if format != archiveTarGz {
		writeError(w, http.StatusBadRequest, "archive must be tar.gz")
		return
	}
	name, vol := r.PathValue("name"), r.PathValue("volume")
	dir, err := volumefiles.Clean(p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "path is outside the volume")
		return
	}
	defer rt.folderDownloads.Add(-1)
	if rt.folderDownloads.Add(1) > int64(volumefiles.FolderDownloads()) {
		w.Header().Set("Retry-After", "30")
		writeError(w, http.StatusTooManyRequests, "too many folder downloads are running, try again when one ends")
		return
	}
	if !rt.guardVolumePath(w, r, node, dockerVolume, dir) || !rt.requireVolumeDir(w, r, node, dockerVolume, dir) {
		return
	}
	protected, err := rt.volumeProtectedPaths(r.Context(), dockerVolume)
	if err != nil {
		rt.internalError(w, "api: download volume folder: protected path check failed", err, slog.String("name", name))
		return
	}
	entries, err := listVolumeTree(r.Context(), node, dockerVolume, dir, protected)
	if err != nil {
		var status int
		switch {
		case errors.Is(err, errVolumeFolderProtected):
			status = http.StatusForbidden
			writeError(w, status, msgVolumePathProtected)
		case errors.Is(err, errVolumeFolderTooLarge), errors.Is(err, errVolumeFolderTooMany), errors.Is(err, errVolumeFolderTruncated):
			status = http.StatusRequestEntityTooLarge
			writeError(w, status, err.Error())
		default:
			status = rt.writeVolumeFileError(w, "api: download volume folder: list failed", err, slog.String("name", name))
		}
		rt.auditVolumeFile(r, http.MethodGet, name, vol, dir, status)
		return
	}

	root := vol
	if dir != "." {
		root = path.Base(dir)
	}
	rt.auditVolumeFile(r, http.MethodGet, name, vol, dir, http.StatusOK)
	// A large folder outlives the server's write timeout, but a peer that stops reading must not hold a slot.
	out := newDeadlineWriter(w, streamWriteTimeout())
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": root + ".tar.gz"}))
	w.WriteHeader(http.StatusOK)
	if err := writeVolumeFolder(r.Context(), out, node, dockerVolume, dir, root, entries); err != nil {
		rt.logger.Warn("api: download volume folder: stream aborted", slog.String("error", err.Error()), slog.String("name", name))
		// A cut archive must not look complete.
		panic(http.ErrAbortHandler)
	}
	out.Flush()
}

// requireVolumeDir walks dir from the root, so no part of it is a symlink or a file.
func (rt *Router) requireVolumeDir(w http.ResponseWriter, r *http.Request, node VolumeFileNode, dockerVolume, dir string) bool {
	if dir == "." {
		return true
	}
	parent := "."
	for _, part := range strings.Split(dir, "/") {
		entries, _, err := node.VolumeList(r.Context(), dockerVolume, parent, maxVolumeListing)
		if err != nil {
			rt.writeVolumeFileError(w, "api: download volume folder: check path failed", err, slog.String("name", r.PathValue("name")))
			return false
		}
		kind := ""
		for _, e := range entries {
			if e.Name == part {
				kind = e.Type
				break
			}
		}
		switch kind {
		case "dir":
		case "":
			writeError(w, http.StatusNotFound, "no such folder in this volume")
			return false
		default:
			writeError(w, http.StatusBadRequest, "path is not a folder")
			return false
		}
		parent = path.Join(parent, part)
	}
	return true
}

// listVolumeTree lists the folders and regular files under dir. Symlinks and
// special files are left out and never followed.
func listVolumeTree(ctx context.Context, node VolumeFileNode, dockerVolume, dir string, protected func(string) bool) ([]volumefiles.Entry, error) {
	maxBytes, maxEntries := volumefiles.FolderMaxBytes(), volumefiles.FolderMaxEntries()
	var out []volumefiles.Entry
	var size int64
	pending := []string{dir}
	for len(pending) > 0 {
		cur := pending[0]
		pending = pending[1:]
		entries, truncated, err := node.VolumeList(ctx, dockerVolume, cur, min(maxEntries+1, maxVolumeListing))
		if err != nil {
			return nil, fmt.Errorf("api: list volume folder %q: %w", cur, err)
		}
		if truncated {
			return nil, errVolumeFolderTruncated
		}
		for _, e := range entries {
			// The path comes from the node, possibly a remote agent.
			clean, err := volumefiles.Clean(e.Path)
			if err != nil || clean != e.Path || path.Dir(clean) != cur {
				return nil, volumefiles.ErrPathEscapes
			}
			if protected != nil && protected(clean) {
				return nil, errVolumeFolderProtected
			}
			switch e.Type {
			case "dir":
				pending = append(pending, clean)
			case "file":
				if e.Size > maxBytes-size {
					return nil, errVolumeFolderTooLarge
				}
				size += e.Size
			default:
				continue
			}
			if len(out) >= maxEntries {
				return nil, errVolumeFolderTooMany
			}
			out = append(out, e)
		}
	}
	return out, nil
}

func writeVolumeFolder(ctx context.Context, w io.Writer, node VolumeFileNode, dockerVolume, dir, root string, entries []volumefiles.Entry) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		rel := e.Path
		if dir != "." {
			rel = strings.TrimPrefix(rel, dir+"/")
		}
		modTime, _ := time.Parse(time.RFC3339, e.ModTime)
		hdr := &tar.Header{Name: path.Join(root, rel), Mode: int64(entryPerm(e.Mode)), ModTime: modTime}
		if e.Type == "dir" {
			hdr.Typeflag, hdr.Name = tar.TypeDir, hdr.Name+"/"
		} else {
			hdr.Typeflag, hdr.Size = tar.TypeReg, e.Size
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return fmt.Errorf("api: archive %q: %w", e.Path, err)
		}
		if e.Type == "dir" {
			continue
		}
		if err := copyVolumeFile(ctx, tw, node, dockerVolume, e); err != nil {
			return fmt.Errorf("api: archive %q: %w", e.Path, err)
		}
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("api: close folder archive: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("api: close folder archive: %w", err)
	}
	return nil
}

// copyVolumeFile writes exactly the listed size; a file that shrank is an error.
func copyVolumeFile(ctx context.Context, w io.Writer, node VolumeFileNode, dockerVolume string, e volumefiles.Entry) error {
	rc, err := node.VolumeRead(ctx, dockerVolume, e.Path)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	_, err = io.CopyN(w, rc, e.Size)
	return err
}

// entryPerm reads the "-rw-r--r--" form a listing carries.
func entryPerm(mode string) fs.FileMode {
	if len(mode) < 9 {
		return 0o644
	}
	var perm fs.FileMode
	for _, c := range mode[len(mode)-9:] {
		perm <<= 1
		if c != '-' {
			perm |= 1
		}
	}
	return perm
}

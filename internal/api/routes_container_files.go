package api

import (
	"archive/tar"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultContainerFilesDownloadMB = 100
	defaultContainerFilesListScanMB = 32
	containerFilesMaxPathLen        = 4096
	defaultContainerFilesMaxEntries = 5000
	containerFilesCopyTimeout       = 5 * time.Minute
	// Tar framing around one file: header block plus end-of-archive padding.
	containerFilesTarOverhead = 64 << 10
)

// registerContainerFileRoutes wires the container file manager. Every route sits at
// AbilityRoot like exec, since reading or changing files gives the same access.
func (rt *Router) registerContainerFileRoutes(mux *http.ServeMux) {
	// ref: c5b416f88db4
	mux.HandleFunc("GET /api/v1/apps/{name}/container-files", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleContainerFilesList))
	mux.HandleFunc("GET /api/v1/apps/{name}/container-files/download", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleContainerFilesDownload))
	mux.HandleFunc("PUT /api/v1/apps/{name}/container-files", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleContainerFilesWrite))
	mux.HandleFunc("POST /api/v1/apps/{name}/container-files/mkdir", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleContainerFilesMkdir))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/container-files", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleContainerFilesDelete))
	mux.HandleFunc("GET /api/v1/apps/{name}/log-files", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleListLogFiles))
	mux.HandleFunc("GET /api/v1/apps/{name}/log-files/tail", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleTailLogFile))
}

type containerFileEntry struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"mtime"`
}

type containerFilesResponse struct {
	Path      string               `json:"path"`
	Entries   []containerFileEntry `json:"entries"`
	Truncated bool                 `json:"truncated,omitempty"`
}

// cleanContainerPath accepts only an absolute path with no NUL and no dot-dot segment,
// so a request can never name anything but a literal location in the container.
func cleanContainerPath(raw string) (string, error) {
	if raw == "" || len(raw) > containerFilesMaxPathLen {
		return "", errors.New("path is required and must be at most 4096 bytes")
	}
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("path must not contain NUL")
	}
	if !strings.HasPrefix(raw, "/") {
		return "", errors.New("path must be absolute")
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", errors.New("path must not contain a parent (..) segment")
		}
	}
	return path.Clean(raw), nil
}

// containerFilesMB reads a positive int setting; the listing cap uses it as a plain count.
func (rt *Router) containerFilesMB(r *http.Request, key string, fallback int) int64 {
	if n := rt.runtimeSettings.Int(r.Context(), key); n > 0 {
		return int64(n)
	}
	return int64(fallback)
}

// containerFilesTarget runs the shared gates (exec access, running container, archive
// support) and returns the archive runtime plus the container id.
func (rt *Router) containerFilesTarget(w http.ResponseWriter, r *http.Request) (docker.ArchiveRuntime, string, string, bool) {
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "exec is not configured on this control plane")
		return nil, "", "", false
	}
	p, err := cleanContainerPath(r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, "", "", false
	}
	name := r.PathValue("name")
	svc, ok := rt.loadExecApp(w, r, name)
	if !ok || !rt.requireExecAccess(w, svc) {
		return nil, "", "", false
	}
	nodeRuntime, state, ok := rt.resolveExecContainer(w, r, svc)
	if !ok {
		return nil, "", "", false
	}
	ar, ok := nodeRuntime.(docker.ArchiveRuntime)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this app's node does not support file browsing")
		return nil, "", "", false
	}
	return ar, state.ID, p, true
}

func (rt *Router) writeContainerFilesErr(w http.ResponseWriter, err error, name string) {
	// A remote node agent returns the error as text, so match the message too.
	if errors.Is(err, docker.ErrArchivePathNotFound) || strings.Contains(err.Error(), docker.ErrArchivePathNotFound.Error()) {
		writeError(w, http.StatusNotFound, "path not found in the container")
		return
	}
	rt.internalError(w, "api: container files failed", err, slog.String("name", name))
}

func entryType(mode byte) string {
	switch mode {
	case tar.TypeDir:
		return "dir"
	case tar.TypeSymlink:
		return "symlink"
	case tar.TypeReg:
		return "file"
	}
	return "other"
}

// handleContainerFilesList lists one directory by reading the top level of its archive.
func (rt *Router) handleContainerFilesList(w http.ResponseWriter, r *http.Request) {
	ar, id, p, ok := rt.containerFilesTarget(w, r)
	if !ok {
		return
	}
	scan := rt.containerFilesMB(r, runtimesettings.KeyContainerFilesListScanMB, defaultContainerFilesListScanMB) << 20
	ctx, cancel := context.WithTimeout(r.Context(), containerFilesCopyTimeout)
	defer cancel()

	rc, st, err := ar.CopyFromContainer(ctx, id, p, scan)
	if err != nil {
		rt.writeContainerFilesErr(w, err, r.PathValue("name"))
		return
	}
	defer func() { _ = rc.Close() }()
	if !st.Mode.IsDir() {
		writeError(w, http.StatusBadRequest, "path is not a directory")
		return
	}
	limit := int(rt.containerFilesMB(r, runtimesettings.KeyContainerFilesListMaxEntries, defaultContainerFilesMaxEntries))
	entries, truncated, err := parseDirArchive(rc, st.Name, limit)
	if err != nil {
		rt.writeContainerFilesErr(w, err, r.PathValue("name"))
		return
	}
	if truncated {
		if runner, ok := ar.(containerCommandRunner); ok {
			if listed, more, ok := listDirByExec(ctx, runner, id, p, limit); ok {
				entries, truncated = listed, more
			}
		}
	}
	writeJSON(w, http.StatusOK, containerFilesResponse{Path: p, Entries: entries, Truncated: truncated})
}

// parseDirArchive keeps only direct children of the archived directory. Docker archives the
// whole subtree, so a deep directory can hit the scan cap before every child is seen; that
// list is flagged truncated, as is one over the entry cap.
func parseDirArchive(rc io.Reader, base string, limit int) ([]containerFileEntry, bool, error) {
	base = strings.Trim(base, "/")
	tr := tar.NewReader(rc)
	entries := []containerFileEntry{}
	seen := map[string]bool{}
	truncated := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if errors.Is(err, docker.ErrArchiveTooLarge) || (err != nil && strings.Contains(err.Error(), docker.ErrArchiveTooLarge.Error())) {
			truncated = true
			break
		}
		if err != nil {
			return nil, false, err
		}
		rel := strings.Trim(strings.TrimPrefix(h.Name, "./"), "/")
		if base != "" {
			if rel == base {
				continue
			}
			rel = strings.TrimPrefix(rel, base+"/")
		}
		if rel == "" || rel == "." || rel == ".." || strings.Contains(rel, "/") || seen[rel] {
			continue
		}
		if len(entries) >= limit {
			truncated = true
			break
		}
		seen[rel] = true
		entries = append(entries, containerFileEntry{
			Name: rel, Type: entryType(h.Typeflag), Size: h.Size,
			Mode: strconv.FormatUint(uint64(h.FileInfo().Mode().Perm()), 8), ModTime: h.ModTime.UTC().Format(time.RFC3339),
		})
	}
	sortContainerEntries(entries)
	return entries, truncated, nil
}

func sortContainerEntries(entries []containerFileEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if (entries[i].Type == "dir") != (entries[j].Type == "dir") {
			return entries[i].Type == "dir"
		}
		return entries[i].Name < entries[j].Name
	})
}

// listDirByExec lists only direct children, so a deep tree cannot hide any of them. busybox
// find has no -printf, hence the stat form; ok is false when the image can run neither.
func listDirByExec(ctx context.Context, runner containerCommandRunner, id, dir string, limit int) ([]containerFileEntry, bool, bool) {
	base := []string{"find", dir, "-mindepth", "1", "-maxdepth", "1"}
	gnu := append(append([]string{}, base...), "-printf", `%y|%s|%m|%T@|%f\0`)
	busybox := append(append([]string{}, base...), "-exec", "stat", "-c", "%F|%s|%a|%Y|%n", "{}", "+")
	for _, c := range []struct {
		argv []string
		sep  byte
	}{{gnu, 0}, {busybox, '\n'}} {
		entries, more, err := readDirListing(ctx, runner, id, c.argv, c.sep, limit)
		// find exits non-zero on one unreadable child while still listing the rest.
		if err == nil || len(entries) > 0 {
			sortContainerEntries(entries)
			return entries, more, true
		}
	}
	return nil, false, false
}

// readDirListing stops at the entry cap so a huge directory is not read to the end.
func readDirListing(ctx context.Context, runner containerCommandRunner, id string, argv []string, sep byte, limit int) ([]containerFileEntry, bool, error) {
	rc, err := runner.Exec(ctx, id, argv)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rc.Close() }()
	br := bufio.NewReader(rc)
	entries := []containerFileEntry{}
	for {
		rec, err := br.ReadString(sep)
		if e, ok := parseListingRecord(strings.TrimSuffix(rec, string(rune(sep)))); ok {
			if len(entries) >= limit {
				return entries, true, nil
			}
			entries = append(entries, e)
		}
		if errors.Is(err, io.EOF) {
			return entries, false, nil
		}
		if err != nil {
			return entries, true, err
		}
	}
}

// parseListingRecord reads "type|size|mode|mtime|name", the name last so it may hold "|".
func parseListingRecord(rec string) (containerFileEntry, bool) {
	f := strings.SplitN(rec, "|", 5)
	if len(f) != 5 {
		return containerFileEntry{}, false
	}
	size, sizeErr := strconv.ParseInt(f[1], 10, 64)
	mode, modeErr := strconv.ParseUint(f[2], 8, 32)
	mtime, timeErr := strconv.ParseFloat(f[3], 64)
	name := path.Base(f[4])
	if sizeErr != nil || modeErr != nil || timeErr != nil || name == "." || name == ".." || name == "/" {
		return containerFileEntry{}, false
	}
	typ := "other"
	switch f[0] {
	case "d", "directory":
		typ = "dir"
	case "l", "symbolic link":
		typ = "symlink"
	case "f", "regular file", "regular empty file":
		typ = "file"
	}
	return containerFileEntry{
		Name: name, Type: typ, Size: size, Mode: strconv.FormatUint(mode&0o777, 8),
		ModTime: time.Unix(int64(mtime), 0).UTC().Format(time.RFC3339),
	}, true
}

// handleContainerFilesDownload streams one regular file, refusing directories, links and
// anything over the runtime size cap.
func (rt *Router) handleContainerFilesDownload(w http.ResponseWriter, r *http.Request) {
	ar, id, p, ok := rt.containerFilesTarget(w, r)
	if !ok {
		return
	}
	limit := rt.containerFilesMB(r, runtimesettings.KeyContainerFilesDownloadMaxMB, defaultContainerFilesDownloadMB) << 20
	ctx, cancel := context.WithTimeout(r.Context(), containerFilesCopyTimeout)
	defer cancel()

	rc, st, err := ar.CopyFromContainer(ctx, id, p, limit+containerFilesTarOverhead)
	if err != nil {
		rt.writeContainerFilesErr(w, err, r.PathValue("name"))
		return
	}
	defer func() { _ = rc.Close() }()
	if !st.Mode.IsRegular() {
		writeError(w, http.StatusBadRequest, "path is not a regular file")
		return
	}
	if st.Size > limit {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("file is larger than the %d MB download limit", limit>>20))
		return
	}
	tr := tar.NewReader(rc)
	h, err := tr.Next()
	if err != nil || h.Typeflag != tar.TypeReg {
		writeError(w, http.StatusBadRequest, "path is not a regular file")
		return
	}
	// The stat and the tar header can disagree if the file grew between them.
	if h.Size > limit {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("file is larger than the %d MB download limit", limit>>20))
		return
	}
	rt.auditContainerFileDownload(r, p, h.Size)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.FormatInt(h.Size, 10))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", safeDownloadName(path.Base(p))))
	_, _ = io.Copy(w, io.LimitReader(tr, limit))
}

func safeDownloadName(name string) string {
	return strings.Map(func(c rune) rune {
		if c < 0x20 || c == 0x7f || c == '"' || c == '\\' || c > 0x7e {
			return '_'
		}
		return c
	}, name)
}

// auditContainerFileDownload records which file left the container, since a download can
// carry the same secrets an exec session could read.
func (rt *Router) auditContainerFileDownload(r *http.Request, p string, size int64) {
	rt.auditContainerFile(r, "app.container_file.downloaded", http.StatusOK, map[string]any{"path": p, "size": size})
}

// auditContainerFile writes a named audit row. detail never carries file content.
func (rt *Router) auditContainerFile(r *http.Request, action string, status int, detail map[string]any) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	typ, actorID, actorName, _ := rt.currentActor(r)
	if typ == store.PrincipalTypeUser {
		typ = auditActorSession
	}
	detail["app"] = r.PathValue("name")
	raw, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: typ, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot, Method: r.Method,
		Path: auditRequestPath(r.URL.Path), StatusCode: status, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: string(raw),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save container file audit failed", slog.String("error", err.Error()))
	}
}

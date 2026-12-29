package api

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultLogFileLines = 200
	maxLogFileLines     = 5000
	defaultLogTailMaxKB = 512
	defaultLogCopyMaxMB = 20
	logFilesTimeout     = 20 * time.Second
	logFileLinkHops     = 8
)

// Where apps and web servers usually write logs; missing folders are skipped by find.
var logFileRoots = []string{"/var/log", "/var/www", "/app", "/srv", "/usr/src/app", "/opt", "/home", "/rails/log", "/usr/local/tomcat/logs"}

// Never readable as a log: kernel views, devices and mounted secrets.
var logFileDenied = []string{"/proc", "/sys", "/dev", "/run/secrets", "/var/run/secrets"}

var pemEndRe = lazyre.New(`-----END [A-Z ]*PRIVATE KEY-----`)

type logFileEntry struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

type logFilesResponse struct {
	Files     []logFileEntry `json:"files"`
	Truncated bool           `json:"truncated,omitempty"`
	// Searchable is false when the image has no find, so a path has to be typed.
	Searchable bool `json:"searchable"`
}

type logFileTailResponse struct {
	Path      string   `json:"path"`
	Size      int64    `json:"size"`
	Lines     []string `json:"lines"`
	Truncated bool     `json:"truncated,omitempty"`
}

type logFileRefusal struct {
	status int
	msg    string
}

func (e *logFileRefusal) Error() string { return e.msg }

func refuseLogFile(status int, msg string) error { return &logFileRefusal{status: status, msg: msg} }

func logFileDeniedPath(p string) bool {
	// ref: 890767a2f2d9
	for _, d := range logFileDenied {
		if p == d || strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

// logFilesTarget applies the container file gates: exec access on and a running container.
func (rt *Router) logFilesTarget(w http.ResponseWriter, r *http.Request) (docker.Runtime, docker.ArchiveRuntime, string, *store.DesiredService, bool) {
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "exec is not configured on this control plane")
		return nil, nil, "", nil, false
	}
	svc, ok := rt.loadExecApp(w, r, r.PathValue("name"))
	if !ok || !rt.requireExecAccess(w, svc) {
		return nil, nil, "", nil, false
	}
	nodeRuntime, state, ok := rt.resolveExecContainer(w, r, svc)
	if !ok {
		return nil, nil, "", nil, false
	}
	ar, ok := nodeRuntime.(docker.ArchiveRuntime)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this app's node does not support reading files")
		return nil, nil, "", nil, false
	}
	return nodeRuntime, ar, state.ID, svc, true
}

func execOutput(ctx context.Context, run docker.Runtime, id string, limit int64, argv []string) ([]byte, error) {
	rc, err := run.Exec(ctx, id, argv)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(io.LimitReader(rc, limit))
}

func statLogPath(ctx context.Context, ar docker.ArchiveRuntime, id, p string) (docker.PathStat, error) {
	rc, st, err := ar.CopyFromContainer(ctx, id, p, containerFilesTarOverhead)
	if err != nil {
		return st, err
	}
	_ = rc.Close()
	return st, nil
}

// realContainerPath follows every link in p, by readlink or, without it, one stat per component.
func realContainerPath(ctx context.Context, run docker.Runtime, ar docker.ArchiveRuntime, id, p string) (string, error) {
	out, err := execOutput(ctx, run, id, containerFilesMaxPathLen, []string{"readlink", "-f", p})
	if got := strings.TrimSuffix(string(out), "\n"); err == nil && strings.HasPrefix(got, "/") {
		return path.Clean(got), nil
	}
	resolved := "/"
	for _, part := range strings.Split(strings.Trim(p, "/"), "/") {
		resolved = path.Join(resolved, part)
		for hop := 0; ; hop++ {
			if logFileDeniedPath(resolved) {
				return resolved, nil
			}
			st, err := statLogPath(ctx, ar, id, resolved)
			if err != nil {
				return "", err
			}
			if st.Mode&os.ModeSymlink == 0 {
				break
			}
			if hop >= logFileLinkHops || st.LinkTarget == "" {
				return "", refuseLogFile(http.StatusForbidden, "this path goes through a link that cannot be followed safely")
			}
			if path.IsAbs(st.LinkTarget) {
				resolved = path.Clean(st.LinkTarget)
			} else {
				resolved = path.Join(path.Dir(resolved), st.LinkTarget)
			}
		}
	}
	return resolved, nil
}

// resolveLogFile returns the real path and size of a readable log file, or a refusal.
func resolveLogFile(ctx context.Context, run docker.Runtime, ar docker.ArchiveRuntime, id, p string, svc *store.DesiredService) (string, int64, error) {
	refused := refuseLogFile(http.StatusForbidden, "system and secret paths cannot be read as log files")
	if logFileDeniedPath(p) {
		return "", 0, refused
	}
	st, err := statLogPath(ctx, ar, id, p)
	if err != nil {
		return "", 0, err
	}
	isLink := st.Mode&os.ModeSymlink != 0
	resolved, err := realContainerPath(ctx, run, ar, id, p)
	if err != nil {
		return "", 0, err
	}
	if logFileDeniedPath(resolved) {
		return "", 0, refused
	}
	for _, f := range svc.Files {
		if !f.Secret {
			continue
		}
		secret := path.Clean(f.Path)
		if secret == p || secret == resolved {
			return "", 0, refused
		}
		// The configured path can itself go through a link, such as /var/run to /run.
		target, err := realContainerPath(ctx, run, ar, id, secret)
		if err != nil && !errors.Is(err, docker.ErrArchivePathNotFound) {
			return "", 0, err
		}
		if err == nil && target == resolved {
			return "", 0, refused
		}
	}
	if isLink {
		dir, err := realContainerPath(ctx, run, ar, id, path.Dir(p))
		if err != nil {
			return "", 0, err
		}
		if !strings.HasPrefix(resolved, strings.TrimSuffix(dir, "/")+"/") {
			return "", 0, refuseLogFile(http.StatusForbidden, "this file is a link that leaves its folder, so it is not followed")
		}
	}
	if resolved != p {
		if st, err = statLogPath(ctx, ar, id, resolved); err != nil {
			return "", 0, err
		}
	}
	if !st.Mode.IsRegular() {
		return "", 0, refuseLogFile(http.StatusBadRequest, "path is not a regular file")
	}
	return resolved, st.Size, nil
}

// readLogFileEnd returns up to window bytes from the end of the file, using tail or the copy path.
func readLogFileEnd(ctx context.Context, run docker.Runtime, ar docker.ArchiveRuntime, id, p string, size, window, copyMax int64) ([]byte, error) {
	out, err := execOutput(ctx, run, id, window, []string{"tail", "-c", strconv.FormatInt(window, 10), p})
	if err == nil {
		return out, nil
	}
	tooLarge := refuseLogFile(http.StatusRequestEntityTooLarge,
		fmt.Sprintf("this image has no usable tail command and the file is larger than the %d MB copy limit", copyMax>>20))
	if size > copyMax {
		return nil, tooLarge
	}
	rc, _, err := ar.CopyFromContainer(ctx, id, p, copyMax+containerFilesTarOverhead)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	tr := tar.NewReader(rc)
	h, err := tr.Next()
	if err != nil || h.Typeflag != tar.TypeReg {
		return nil, refuseLogFile(http.StatusBadRequest, "path is not a regular file")
	}
	if h.Size > copyMax {
		return nil, tooLarge
	}
	if h.Size > window {
		if _, err := io.CopyN(io.Discard, tr, h.Size-window); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(io.LimitReader(tr, window))
}

// maskedLogLines masks the whole window before splitting, so a multi-line secret is caught.
// cut means the window starts mid file: the first line is dropped, it may hold half a secret.
func maskedLogLines(raw []byte, cut bool, lines int, svc *store.DesiredService) []string {
	text := strings.ToValidUTF8(string(raw), "?")
	if cut {
		_, text, _ = strings.Cut(text, "\n")
	}
	text = secretmask.MaskEdges(text, cut, repairSecrets(svc)...)
	if cut {
		if end := pemEndRe.FindStringIndex(text); end != nil && !strings.Contains(text[:end[0]], "-----BEGIN ") {
			text = text[end[1]:]
		}
	}
	text = strings.TrimSuffix(repairCleaner(svc)(text), "\n")
	if text == "" {
		return []string{}
	}
	out := strings.Split(text, "\n")
	if len(out) > lines {
		out = out[len(out)-lines:]
	}
	return out
}

func (rt *Router) writeLogFileErr(w http.ResponseWriter, err error, name string) {
	var refusal *logFileRefusal
	if errors.As(err, &refusal) {
		writeError(w, refusal.status, refusal.msg)
		return
	}
	rt.writeContainerFilesErr(w, err, name)
}

// handleListLogFiles lists the log files found inside the running container.
func (rt *Router) handleListLogFiles(w http.ResponseWriter, r *http.Request) {
	run, _, id, svc, ok := rt.logFilesTarget(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), logFilesTimeout)
	defer cancel()

	argv := append([]string{"find"}, logFileRoots...)
	argv = append(argv, "-maxdepth", "6", "(", "-name", "node_modules", "-o", "-name", "vendor", "-o", "-name", ".git", ")", "-prune",
		"-o", "-type", "f", "(", "-name", "*.log", "-o", "-name", "error_log", ")", "-exec", "stat", "-c", "%s|%Y|%n", "{}", "+")
	out, err := execOutput(ctx, run, id, int64(execMaxOutputBytes), argv)
	res := logFilesResponse{Files: []logFileEntry{}, Searchable: true}
	// find exits non-zero for a missing root while still listing the others.
	var exit *docker.ExecExitError
	if err != nil && len(out) == 0 && (!errors.As(err, &exit) || exit.ExitCode >= 126) {
		rt.logger.Debug("api: log files: find unavailable", slog.String("name", svc.Name), slog.String("error", err.Error()))
		res.Searchable = false
	}
	// A timeout, a killed find or a full buffer leaves a partial list, whose last record may be cut short.
	partial := len(out) >= execMaxOutputBytes || (err != nil && (!errors.As(err, &exit) || exit.ExitCode >= 126))
	whole := out[:bytes.LastIndexByte(out, '\n')+1]
	res.Truncated = res.Searchable && (partial || len(whole) < len(out))
	res.Files = parseLogFileList(string(whole))
	if limit := int(rt.containerFilesMB(r, runtimesettings.KeyContainerFilesListMaxEntries, defaultContainerFilesMaxEntries)); len(res.Files) > limit {
		res.Files, res.Truncated = res.Files[:limit], true
	}
	writeJSON(w, http.StatusOK, res)
}

// parseLogFileList reads "size|mtime|path" lines, newest first.
func parseLogFileList(out string) []logFileEntry {
	files := []logFileEntry{}
	for _, rec := range strings.Split(out, "\n") {
		f := strings.SplitN(rec, "|", 3)
		if len(f) != 3 || !strings.HasPrefix(f[2], "/") || logFileDeniedPath(f[2]) {
			continue
		}
		size, sizeErr := strconv.ParseInt(f[0], 10, 64)
		mtime, timeErr := strconv.ParseInt(f[1], 10, 64)
		if sizeErr != nil || timeErr != nil {
			continue
		}
		files = append(files, logFileEntry{Path: f[2], Size: size, Modified: time.Unix(mtime, 0).UTC().Format(time.RFC3339)})
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Modified > files[j].Modified })
	return files
}

// handleTailLogFile returns the last lines of one file in the running container, with secrets masked.
func (rt *Router) handleTailLogFile(w http.ResponseWriter, r *http.Request) {
	p, err := cleanContainerPath(r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	lines := defaultLogFileLines
	if v := r.URL.Query().Get("lines"); v != "" {
		if lines, err = strconv.Atoi(v); err != nil || lines < 1 || lines > maxLogFileLines {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("lines must be from 1 to %d", maxLogFileLines))
			return
		}
	}
	run, ar, id, svc, ok := rt.logFilesTarget(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), logFilesTimeout)
	defer cancel()

	resolved, size, err := resolveLogFile(ctx, run, ar, id, p, svc)
	if err != nil {
		rt.writeLogFileErr(w, err, svc.Name)
		return
	}
	window := rt.containerFilesMB(r, runtimesettings.KeyLogFilesTailMaxKB, defaultLogTailMaxKB) << 10
	copyMax := rt.containerFilesMB(r, runtimesettings.KeyLogFilesCopyMaxMB, defaultLogCopyMaxMB) << 20
	raw, err := readLogFileEnd(ctx, run, ar, id, resolved, size, window, copyMax)
	if err != nil {
		rt.writeLogFileErr(w, err, svc.Name)
		return
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		writeError(w, http.StatusUnsupportedMediaType, "this file is not text")
		return
	}
	setAuditPolledRead(w, "app.log_file.read", svc.Name+"\x00"+p+"\x00"+r.URL.Query().Get(execReplicaQueryParam), map[string]string{"app": svc.Name, "path": p})
	// The file can grow after the stat, so a full window counts as cut too.
	cut := size > window || int64(len(raw)) >= window
	writeJSON(w, http.StatusOK, logFileTailResponse{
		Path: p, Size: size, Truncated: cut, Lines: maskedLogLines(raw, cut, lines, svc),
	})
}

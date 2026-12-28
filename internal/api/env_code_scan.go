package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/importplan"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/internal/store"
)

const envCodeScanTimeout = 2 * time.Minute

// envCodeScanProvided are set by the platform, the image or the runtime, so code may read them undeclared.
var envCodeScanProvided = map[string]bool{
	"PORT": true, "HOST": true, "HOSTNAME": true, "HOME": true, "PATH": true, "USER": true, "PWD": true, "SHELL": true,
	"LANG": true, "TZ": true, "TMPDIR": true, "TERM": true, "CI": true, "NODE_ENV": true, "DEV": true, "PROD": true,
	"MODE": true, "BASE_URL": true, "SSR": true,
}

type envCodeMissing struct {
	Key    string `json:"key"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Secret bool   `json:"secret"`
}

type envCodeUnused struct {
	Key string `json:"key"`
	// Kind is plain, secret, database or vault.
	Kind string `json:"kind"`
}

type envCodeScanResponse struct {
	Commit    string           `json:"commit"`
	Files     int              `json:"files"`
	Truncated bool             `json:"truncated"`
	Missing   []envCodeMissing `json:"missing"`
	Unused    []envCodeUnused  `json:"unused"`
	// Inherited are read names a shared scope provides.
	Inherited []envCodeInherited `json:"inherited"`
}

// envCodeDefined maps every name the app defines to its kind; values are never read.
func (rt *Router) envCodeDefined(ctx context.Context, svc *store.DesiredService) (map[string]string, error) {
	// ref: 4e51b57dd476
	out := map[string]string{}
	for k := range svc.Env {
		out[k] = "plain"
	}
	for k := range svc.DatabaseEnv {
		out[k] = "database"
	}
	for k := range svc.VaultEnv {
		out[k] = "vault"
	}
	env, err := rt.envContractEnv(ctx, svc)
	if err != nil {
		return nil, err
	}
	for k := range env {
		if out[k] == "" {
			out[k] = "secret"
		}
	}
	return out, nil
}

func envCodeCompare(defined map[string]string, scan importplan.EnvScan) envCodeScanResponse {
	out := envCodeScanResponse{Files: scan.Files, Truncated: scan.Truncated, Missing: []envCodeMissing{}, Unused: []envCodeUnused{}, Inherited: []envCodeInherited{}}
	for _, r := range scan.Reads {
		if defined[r.Key] == "" && !envCodeScanProvided[r.Key] {
			out.Missing = append(out.Missing, envCodeMissing{Key: r.Key, File: r.File, Line: r.Line, Secret: importplan.KeyLooksSecret(r.Key)})
		}
	}
	// A cut off scan cannot prove that nothing reads a name.
	if !scan.Truncated {
		for k, kind := range defined {
			if !scan.Mentioned[k] && !envCodeScanProvided[k] {
				out.Unused = append(out.Unused, envCodeUnused{Key: k, Kind: kind})
			}
		}
		slices.SortFunc(out.Unused, func(a, b envCodeUnused) int { return strings.Compare(a.Key, b.Key) })
	}
	return out
}

func (rt *Router) envCodeScanLimits(ctx context.Context) importplan.EnvScanLimits {
	l := importplan.EnvScanLimits{MaxFiles: 5000, MaxBytes: 50 << 20}
	if rt.runtimeSettings != nil {
		l.MaxFiles = rt.runtimeSettings.Limit(ctx, runtimesettings.KeyEnvCodeScanMaxFiles)
		l.MaxBytes = int64(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyEnvCodeScanMaxMB)) << 20
	}
	return l
}

// handleScanEnvCode handles POST /api/v1/apps/{name}/env/code-scan: names the code reads against names the app has.
func (rt *Router) handleScanEnvCode(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, ok := rt.loadRevealApp(w, r, name)
	if !ok {
		return
	}
	defined, err := rt.envCodeDefined(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: env code scan: list variables failed", err, slog.String("name", name))
		return
	}
	inherited, err := rt.envCodeInheritedKeys(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: env code scan: list shared variables failed", err, slog.String("name", name))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), envCodeScanTimeout)
	defer cancel()
	root, commit, cleanup, ok := rt.envCodeSource(ctx, w, name)
	if !ok {
		return
	}
	defer cleanup()
	wanted := make([]string, 0, len(defined))
	for k := range defined {
		wanted = append(wanted, k)
	}
	scan, err := importplan.ScanEnvReads(root, wanted, rt.envCodeScanLimits(ctx))
	if err != nil {
		rt.logger.Warn("api: env code scan failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusUnprocessableEntity, "the code could not be read, check the base directory")
		return
	}
	res := envCodeCompare(defined, scan)
	envCodeApplyInherited(&res, inherited)
	res.Commit = commit
	writeJSON(w, http.StatusOK, res)
}

// envCodeSource puts the app's code in a temporary directory: its git source, else its newest upload.
func (rt *Router) envCodeSource(ctx context.Context, w http.ResponseWriter, name string) (root, commit string, cleanup func(), ok bool) {
	gitErr := error(store.ErrGitSourceNotFound)
	var gs *store.GitSource
	if rt.gitSources != nil && rt.sourceCache != nil {
		gs, gitErr = rt.gitSources.GetGitSource(ctx, name)
	}
	if errors.Is(gitErr, store.ErrGitSourceNotFound) {
		return rt.envCodeUploadSource(ctx, w, name)
	}
	if gitErr != nil {
		rt.internalError(w, "api: env code scan: load git source failed", gitErr, slog.String("name", name))
		return "", "", nil, false
	}
	token, scope := rt.cloneCredential(ctx, name, gs.RepoURL, true)
	dir, commit, cleanup, err := rt.gitCheckout(sourcecache.WithScope(ctx, scope), gs.RepoURL, gs.Branch, token)
	if err != nil {
		rt.logger.Warn("api: env code scan: checkout failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "the repository could not be fetched")
		return "", "", nil, false
	}
	return filepath.Join(dir, filepath.Clean("/"+gs.BaseDirectory)), commit, cleanup, true
}

func (rt *Router) envCodeUploadSource(ctx context.Context, w http.ResponseWriter, name string) (root, commit string, cleanup func(), ok bool) {
	st := rt.uploadStore()
	var uploads []sourceupload.Meta
	if st != nil {
		var err error
		if uploads, err = st.List(name); err != nil {
			rt.internalError(w, "api: env code scan: list uploads failed", err, slog.String("name", name))
			return "", "", nil, false
		}
	}
	if len(uploads) == 0 {
		writeError(w, http.StatusConflict, "connect a git source or upload the code to scan this app")
		return "", "", nil, false
	}
	dir, err := os.MkdirTemp("", "envscan-*")
	if err != nil {
		rt.internalError(w, "api: env code scan: temp dir failed", err)
		return "", "", nil, false
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	if _, err := st.Extract(ctx, name, uploads[0].Hash, dir); err != nil {
		cleanup()
		rt.logger.Warn("api: env code scan: extract upload failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusUnprocessableEntity, "the uploaded code could not be read, upload it again")
		return "", "", nil, false
	}
	return dir, "", cleanup, true
}

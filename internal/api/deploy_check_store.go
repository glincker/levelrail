package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	checkKindContract = "contract"
	checkKindPage     = "page"
	// checkKindAttempt marks a document being read. One left behind means the
	// process died while reading it, so the sampler does not try it again.
	checkKindAttempt = "attempt"
)

var (
	errNoCheckStore  = errors.New("this control plane has no data directory")
	errCheckTooLarge = errors.New("the result is larger than the size limit")
)

// checkDir is where an app's deploy checks are kept, like SBOM files.
func (rt *Router) checkDir(app string) (string, error) {
	// ref: 401f848daedf
	if rt.dataDir == "" {
		return "", errNoCheckStore
	}
	if app == "" || app != filepath.Base(app) || strings.HasPrefix(app, ".") {
		return "", fs.ErrInvalid
	}
	return filepath.Join(rt.dataDir, "deploychecks", app), nil
}

func (rt *Router) checkFile(app, attemptID, kind string) (string, error) {
	dir, err := rt.checkDir(app)
	if err != nil {
		return "", err
	}
	if attemptID == "" || attemptID != filepath.Base(attemptID) || strings.HasPrefix(attemptID, ".") {
		return "", fs.ErrInvalid
	}
	return filepath.Join(dir, attemptID+"."+kind+".json"), nil
}

// loadCheck reads a stored check into out, false when there is none.
func (rt *Router) loadCheck(app, attemptID, kind string, out any) (bool, error) {
	p, err := rt.checkFile(app, attemptID, kind)
	if errors.Is(err, errNoCheckStore) || errors.Is(err, fs.ErrInvalid) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	raw, err := os.ReadFile(p) //nolint:gosec // both path parts are checked by checkFile
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Checked before decoding, so out stays empty when the file is not usable.
	if !json.Valid(raw) {
		rt.logger.Warn("api: deploy checks: stored result is damaged", slog.String("name", app), slog.String("deploy_id", attemptID), slog.String("kind", kind))
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

// saveCheck writes a check and keeps the newest of its kind for the app.
func (rt *Router) saveCheck(app, attemptID, kind string, v any) error {
	p, err := rt.checkFile(app, attemptID, kind)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if int64(len(raw)) > envInt64("APP_DEPLOY_CHECK_MAX_BYTES", 2<<20) {
		return errCheckTooLarge
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := writeCheckFile(p, raw); err != nil {
		return err
	}
	rt.pruneChecks(filepath.Dir(p), kind, envInt("APP_DEPLOY_CHECKS_KEEP", 20))
	return nil
}

// writeCheckFile replaces p in one step. Its own temp name keeps two writers apart.
func writeCheckFile(p string, raw []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(p), ".check-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(raw)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func (rt *Router) dropCheck(app, attemptID, kind string) error {
	p, err := rt.checkFile(app, attemptID, kind)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// forgetDeployChecks removes everything stored for apps that are gone for good.
func (rt *Router) forgetDeployChecks(apps ...string) {
	for _, app := range apps {
		dir, err := rt.checkDir(app)
		if err != nil {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			rt.logger.Warn("api: delete app: remove deploy checks failed", slog.String("name", app), slog.String("error", err.Error()))
		}
	}
}

func (rt *Router) pruneChecks(dir, kind string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type file struct {
		name string
		at   time.Time
	}
	var files []file
	for _, e := range entries {
		if info, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), "."+kind+".json") {
			files = append(files, file{e.Name(), info.ModTime()})
		}
	}
	slices.SortFunc(files, func(a, b file) int { return b.at.Compare(a.at) })
	for i := keep; i < len(files); i++ {
		_ = os.Remove(filepath.Join(dir, files[i].name))
	}
}

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/brand"
	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/safemode"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// envSafeModeServeRoutes set to false keeps the built in proxy off during safe mode.
	envSafeModeServeRoutes = "APP_SAFE_MODE_SERVE_ROUTES"
	// envSafeModeRouteAttempts is how many unclean ends in a row keep the proxy off.
	envSafeModeRouteAttempts     = "APP_SAFE_MODE_ROUTE_ATTEMPTS"
	defaultSafeModeRouteAttempts = 3
	// safeModeRoutesMarker counts the proxy runs in safe mode that did not end cleanly, so a
	// proxy that keeps crashing the process stays off and the recovery page stays reachable.
	safeModeRoutesMarker = "safe-mode-routes.attempt"
	safeModeKeyTimeout   = 20 * time.Second
)

// startSafeModeRoutes serves the last sealed route snapshot without reconciling or
// writing the database. It never fails safe mode: the status says what happened.
func startSafeModeRoutes(ctx context.Context, logger *slog.Logger) (safemode.RoutesStatus, func()) {
	// ref: f97500333f4b
	noop := func() {}
	if on, err := strconv.ParseBool(os.Getenv(envSafeModeServeRoutes)); err == nil && !on {
		logger.Warn("safe mode: the built in proxy is off", slog.String("disabled_by", envSafeModeServeRoutes))
		return safemode.RoutesStatus{Note: "The built in proxy is off during safe mode (" + envSafeModeServeRoutes + "=false)."}, noop
	}
	off := safemode.RoutesStatus{Note: "The built in proxy is not serving: no usable route snapshot. The log has the reason."}

	dataDir := dataDirFromEnv()
	marker := filepath.Join(dataDir, safeModeRoutesMarker)
	attempts, err := safeModeRouteAttempts(marker)
	if err != nil {
		logger.Error("safe mode: not starting the proxy, the attempt marker is not readable", slog.String("delete_to_retry", marker), slog.String("error", err.Error()))
		return safemode.RoutesStatus{Note: "The built in proxy is not serving: " + safeModeRoutesMarker + " is not readable. Delete it in the data directory and restart to try again."}, noop
	}
	if limit := safeModeRouteAttemptLimit(os.Getenv); attempts >= limit {
		logger.Error("safe mode: not starting the proxy, earlier attempts did not exit cleanly",
			slog.Int("attempts", attempts), slog.Int("limit", limit), slog.String("delete_to_retry", marker))
		return safemode.RoutesStatus{Note: fmt.Sprintf("The built in proxy is not serving: it did not exit cleanly %d times. Delete %s in the data directory and restart to try again.", attempts, safeModeRoutesMarker)}, noop
	}

	keyCtx, cancel := context.WithTimeout(ctx, safeModeKeyTimeout)
	defer cancel()
	key, err := loadMasterKeyReadOnly(keyCtx, dataDir)
	if err != nil {
		logger.Error("safe mode: cannot unseal the route snapshot, the proxy is not serving", slog.String("error", err.Error()))
		return off, noop
	}
	b, err := loadBrand()
	if err != nil {
		b = &brand.Brand{}
	}
	edge, err := loadIngressEdge(logger, b)
	if err != nil {
		logger.Error("safe mode: ingress settings are invalid, the proxy is not serving", slog.String("error", err.Error()))
		return off, noop
	}
	certs, err := store.OpenReadOnlyCertStore(filepath.Join(dataDir, storeFilename))
	if err != nil {
		logger.Error("safe mode: cannot open certificate storage, the proxy is not serving", slog.String("error", err.Error()))
		return off, noop
	}
	if err := os.WriteFile(marker, []byte(strconv.Itoa(attempts+1)), 0o600); err != nil {
		_ = certs.Close()
		logger.Error("safe mode: cannot write the proxy attempt marker, the proxy is not serving", slog.String("error", err.Error()))
		return off, noop
	}

	driver := ingressdriver.New(logger)
	ingressdriver.RequireGeoSource(true)
	stop := func() {
		if err := driver.Stop(context.Background()); err != nil {
			logger.Error("safe mode: stopping the proxy", slog.String("error", err.Error()))
		}
		ingressdriver.RequireGeoSource(false)
		_ = certs.Close()
		clearSafeModeRouteAttempts(logger, dataDir)
	}
	st := setupIngressSnapshot(ctx, logger, driver, certs, secrets.NewManager(nil, key), edge)()
	if !st.Restored {
		return off, stop
	}
	saved := st.SavedAt.UTC().Format(time.RFC3339)
	logger.Warn("safe mode: the built in proxy is serving the last saved routes, they may be out of date", slog.String("saved_at", saved))
	return safemode.RoutesStatus{
		Serving: true,
		SavedAt: &st.SavedAt,
		Note:    fmt.Sprintf("The built in proxy is serving the routes saved at %s. They may be out of date.", saved),
	}, stop
}

// safeModeRouteAttempts reads how many proxy runs did not end cleanly. An empty marker is one
// run, and a marker that cannot be read is an error so the proxy stays off.
func safeModeRouteAttempts(marker string) (int, error) {
	raw, err := os.ReadFile(marker) //nolint:gosec // operator-controlled data directory path
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read attempt marker: %w", err)
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 {
		return 0, errors.New("attempt marker does not hold a count")
	}
	return n, nil
}

func safeModeRouteAttemptLimit(getenv func(string) string) int {
	if n, err := strconv.Atoi(getenv(envSafeModeRouteAttempts)); err == nil && n > 0 {
		return n
	}
	return defaultSafeModeRouteAttempts
}

func clearSafeModeRouteAttempts(logger *slog.Logger, dataDir string) {
	if err := os.Remove(filepath.Join(dataDir, safeModeRoutesMarker)); err != nil && !errors.Is(err, os.ErrNotExist) {
		logger.Warn("remove the safe mode proxy attempt marker", slog.String("error", err.Error()))
	}
}

// markBootHealthy clears the failed boots and the safe mode proxy attempts they led to.
func markBootHealthy(ledger *safemode.Ledger, logger *slog.Logger, dataDir string) {
	ledger.MarkHealthy()
	clearSafeModeRouteAttempts(logger, dataDir)
}

// loadMasterKeyReadOnly loads the existing master key. It never creates or rotates one.
func loadMasterKeyReadOnly(ctx context.Context, dataDir string) (*secrets.MasterKey, error) {
	if serialized := os.Getenv("APP_MASTER_KEY"); serialized != "" {
		return loadEnvMasterKey(ctx, serialized)
	}
	path, err := masterKeyPath(dataDir)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path) //nolint:gosec // operator-controlled data directory path
	if err != nil {
		return nil, fmt.Errorf("read master key: %w", err)
	}
	plain, err := openMasterKeyMaterial(ctx, string(raw), os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("open master key: %w", err)
	}
	mk, err := secrets.LoadMasterKey(plain)
	if err != nil {
		return nil, fmt.Errorf("load master key: %w", err)
	}
	return mk, nil
}

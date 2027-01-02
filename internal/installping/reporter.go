package installping

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/demo"
	"github.com/glincker/levelrail/internal/version"
	"github.com/glincker/levelrail/kit/netguard"
)

// minGap keeps a restart loop from sending a heartbeat on every boot.
const minGap = 20 * time.Hour

// Reporter sends the daily heartbeat. Config is read on every tick so a
// settings change needs no restart. Zero fields use the process defaults.
type Reporter struct {
	DataDir     string
	Config      func(context.Context) Config
	Logger      *slog.Logger
	Client      *http.Client
	Getenv      func(string) string
	Version     string
	InContainer func() bool
}

// Tick sends one heartbeat when allowed. It never fails: a ping is best effort.
func (r *Reporter) Tick(ctx context.Context) error {
	// ref: 81475aceeaa2
	getenv, ver, client, inContainer := r.Getenv, r.Version, r.Client, r.InContainer
	if getenv == nil {
		getenv = os.Getenv
	}
	if ver == "" {
		ver = version.Version
	}
	if inContainer == nil {
		inContainer = demo.InContainer
	}
	cfg := r.Config(ctx)
	if Blocked(cfg, r.DataDir, ver, getenv) != "" {
		return nil
	}
	last := filepath.Join(r.DataDir, LastSentFile)
	if fi, err := os.Stat(last); err == nil && time.Since(fi.ModTime()) < minGap {
		return nil
	}
	p, err := Build(r.DataDir, EventHeartbeat, ver, inContainer)
	if err == nil {
		if client == nil {
			client = netguard.NewClient()
		}
		err = Send(ctx, client, cfg.Endpoint, p)
	}
	if err == nil {
		err = os.WriteFile(last, nil, 0o600)
	}
	if err != nil && r.Logger != nil {
		r.Logger.Debug("install ping skipped", slog.String("error", err.Error()))
	}
	return nil
}

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

var _ plugin.Containers = (*docker.Client)(nil)

// setupPlugins starts the plugin supervisor. It returns nil unless the plugins
// feature is on and Docker is reachable, so a default install runs none of it.
func setupPlugins(ctx context.Context, logger *slog.Logger, b *brand.Brand, db *store.DB, client *docker.Client, dataDir string) *plugin.Manager {
	if !experimental.Enabled(experimental.Plugins) || client == nil {
		return nil
	}
	// The Docker guard only accepts absolute plugin paths, so a relative data dir would block every start.
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	cfg := plugin.ConfigFromEnv(b.ShortName, dataDir, os.LookupEnv)
	cfg.UID, cfg.GID = os.Getuid(), os.Getgid()
	if cfg.EgressImage == "" {
		cfg.EgressImage = defaultEgressImage(version.Version)
	}
	mgr := plugin.NewManager(plugin.NewSQLStore(db), client, api.PluginAuditor{DB: db}, cfg, logger)
	settings := runtimesettings.New(db, os.LookupEnv)
	mgr.SetEgressModeSource(func() string { return settings.String(ctx, runtimesettings.KeyPluginsEgressMode) })
	// The shared reaper takes over once it exists; until then the marker of a restore is enough to wait.
	mgr.SetOrphanHold(orphans.New(orphans.Deps{Hold: orphans.NewHoldStore(dataDirFromEnv())}).Held)
	go mgr.Run(ctx)
	return mgr
}

// defaultEgressImage is the release image of v, or "" for a dev build: the
// moving edge tag can lack plugin-egress and crash loop as a second server.
func defaultEgressImage(v string) string {
	tag := version.ImageTag(v)
	if !strings.HasPrefix(v, "v") || tag == "edge" {
		return ""
	}
	return "ghcr.io/glincker/levelrail:" + tag
}

// Env vars for the default marketplace index. Unset means no default source.
const (
	envMarketplaceURL     = "APP_MARKETPLACE_URL"
	envMarketplaceRootKey = "APP_MARKETPLACE_ROOT_KEY"
)

func setupPluginMarketplace(logger *slog.Logger, db *store.DB, mgr *plugin.Manager) *plugin.Marketplace {
	mk, err := plugin.NewMarketplace(plugin.NewSQLMarketStore(db), mgr, os.Getenv(envMarketplaceURL), os.Getenv(envMarketplaceRootKey), version.Version)
	if err != nil {
		logger.Warn("plugin marketplace: default source not configured", "error", err)
	}
	return mk
}

type pluginAlertSender struct{ m *plugin.Manager }

func (s pluginAlertSender) SendPlugin(ctx context.Context, name, secret string, n alerting.PluginNotice) error {
	d, err := s.m.Send(ctx, name, secret, plugin.Notification{
		ID: n.ID, Title: n.Title, Body: n.Body, Status: n.Status, Severity: n.Severity, ResourceID: n.ResourceID, At: n.At, SensitiveLines: n.LogLines,
	})
	if err != nil {
		return err
	}
	if !d.Delivered {
		return fmt.Errorf("plugin %q did not deliver: %s", name, d.Detail)
	}
	return nil
}

func pluginSenderFor(m *plugin.Manager) alerting.PluginSender {
	if m == nil {
		return nil
	}
	return pluginAlertSender{m: m}
}

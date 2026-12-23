package main

import (
	"context"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// wireImageMirror makes every pull, build and daemon follow the saved image mirror.
func wireImageMirror(rs *runtimesettings.Service, db *store.DB, secretsManager *secrets.Manager, logger *slog.Logger) {
	// ref: 8a59435fabb8
	if rs == nil {
		return
	}
	source := func(ctx context.Context) registrymirror.Mirror {
		prefix := rs.String(ctx, runtimesettings.KeyRegistryMirrorPrefix)
		m := registrymirror.Mirror{Rules: rs.List(ctx, runtimesettings.KeyRegistryMirrorRules), PlatformPrefix: prefix}
		if rs.Bool(ctx, runtimesettings.KeyRegistryMirrorAllPulls) {
			m.Prefix = prefix
		}
		return m
	}
	login := func(ctx context.Context, host string) (string, string, bool) {
		want := strings.TrimSpace(rs.String(ctx, runtimesettings.KeyRegistryMirrorCredential))
		if want == "" || db == nil || secretsManager == nil {
			return "", "", false
		}
		cred, err := db.GetRegistryCredential(ctx, want)
		if err != nil {
			cred, err = db.GetRegistryCredentialByName(ctx, want)
		}
		if err != nil {
			logger.Warn("image mirror credential not found", slog.String("error", err.Error()))
			return "", "", false
		}
		if !docker.CredentialFitsImage(cred.RegistryHost, host+"/x") {
			logger.Warn("image mirror credential is for another host", slog.String("mirror_host", host))
			return "", "", false
		}
		password, err := secretsManager.Resolve(ctx, store.RegistryCredentialSecretsKey(cred.ID), "password")
		if err != nil {
			logger.Warn("image mirror credential could not be read", slog.String("error", err.Error()))
			return "", "", false
		}
		return cred.Username, password, true
	}
	registrymirror.SetLive(source, login)
}

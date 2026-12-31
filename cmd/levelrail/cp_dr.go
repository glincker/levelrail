package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

// setupControlPlaneDR starts scheduled off-box encrypted backups and restore
// drills and enables their API routes. It returns nil without a master key,
// because bucket credentials have nowhere safe to live.
func setupControlPlaneDR(ctx context.Context, logger *slog.Logger, db *store.DB, secretsManager *secrets.Manager, masterKeyFilePath, dataDir string, router *api.Router) *cpbackup.Service {
	if secretsManager == nil {
		return nil
	}
	resolver := &objectstore.Resolver{Store: db, Secrets: secretsManager}
	svc := cpbackup.NewService(db, db, cpbackup.ResolverDestinations{Resolver: resolver}, dataDir, version.Version, cpbackup.OptionsFromEnv(os.LookupEnv), logger)
	svc.DrillIdentities = drillIdentities(logger)
	svc.MasterFingerprint = secretsManager.MasterFingerprint
	svc.ManifestSigner = func() (string, func([]byte) string) {
		mk := secretsManager.ActiveKey()
		return mk.Fingerprint(), mk.ManifestMAC
	}
	svc.MasterKeyMissing = func(ctx context.Context) bool {
		fp, err := db.MasterKeyMissingFP(ctx)
		return err == nil && fp != "" && fp == secretsManager.MasterFingerprint()
	}
	resticKeys := func() ([]byte, error) { return resticRepositoryPasswords(ctx, db, secretsManager) }
	caKey := func() ([]byte, error) { return readAgentCAKey(ctx, secretsManager, dataDir) }
	router.SetControlPlaneDR(svc, escrowMaterialReader(masterKeyFilePath, dataDir, os.Getenv, resticKeys, caKey))
	go svc.Run(ctx)
	if rs := router.RuntimeSettings(); rs != nil {
		svc.Standby = &cpbackup.Standby{Svc: svc, DBPath: filepath.Join(dataDir, storeFilename), Config: func(ctx context.Context) cpbackup.StandbyConfig {
			c := rs.CPStandby(ctx)
			return cpbackup.StandbyConfig{TargetID: c.TargetID, Interval: c.Interval, StaleAfter: c.StaleAfter}
		}, Allowed: standbyTargetAllowed(db)}
		standby := svc.Standby
		startWhenConfigured(ctx, cpbackup.StandbyWakeInterval,
			func(c context.Context) bool { return rs.CPStandby(c).TargetID != "" },
			func() { go standby.Run(ctx) })
	}
	if interval := cpbackup.ReplicaInterval(os.LookupEnv); interval > 0 {
		svc.Replica = &cpbackup.Replicator{Svc: svc, DBPath: filepath.Join(dataDir, storeFilename), Interval: interval}
		go svc.Replica.Run(ctx)
		logger.Info("control plane continuous replica enabled", slog.Duration("interval", interval))
	}
	return svc
}

// standbyTargetAllowed keeps built-in buckets, which live on this server, out of the standby copy.
func standbyTargetAllowed(db *store.DB) func(context.Context, string) error {
	return func(ctx context.Context, id string) error {
		t, err := db.GetBackupTarget(ctx, id)
		if err != nil {
			return fmt.Errorf("load backup target: %w", err)
		}
		if t.Provider == store.ProviderBuiltin {
			return errors.New("built-in buckets cannot hold the standby copy")
		}
		return nil
	}
}

func drillIdentities(logger *slog.Logger) []age.Identity {
	path := os.Getenv(cpbackup.EnvDrillIdentityFile)
	if path == "" {
		return nil
	}
	ids, err := cpbackup.ParseIdentityFile(path)
	if err != nil {
		logger.Warn("drill identity unusable, restore drills will only verify checksums", slog.String("error", err.Error()))
		return nil
	}
	return ids
}

// After rotating an env-sourced key, update the env value before building a new escrow bundle.
// agentCAKey reads the sealed CA key; nil reads only the plain key file.
func escrowMaterialReader(masterKeyFilePath, dataDir string, getenv func(string) string, resticKeys, agentCAKey func() ([]byte, error)) api.EscrowMaterialReader {
	if agentCAKey == nil {
		agentCAKey = func() ([]byte, error) { return readAgentCAKey(context.Background(), nil, dataDir) }
	}
	return func() (cpbackup.EscrowMaterial, error) {
		key, err := readMasterKey(masterKeyFilePath, getenv)
		if err != nil {
			return cpbackup.EscrowMaterial{}, err
		}
		files := map[string]string{}
		if data, err := os.ReadFile(filepath.Join(dataDir, agentCACertFilename)); err == nil { //nolint:gosec // fixed file name in the operator data dir
			files[agentCACertFilename] = string(data)
		}
		// Restored as the plain file; the next boot seals it again.
		caKey, err := agentCAKey()
		if err != nil {
			return cpbackup.EscrowMaterial{}, fmt.Errorf("read agent CA key: %w", err)
		}
		if len(caKey) > 0 {
			files[agentCAKeyFilename] = string(caKey)
		}
		// Without the data backup key, losing this host strands every sealed app backup.
		lookup := func(k string) (string, bool) { v := getenv(k); return v, v != "" }
		if path := backup.KeyFilePath(lookup, dataDir); path != "" {
			if data, err := os.ReadFile(path); err == nil { //nolint:gosec // operator-configured key path
				files[cpbackup.BackupKeyFile] = string(data)
			}
		}
		// The database also holds these, but a lost control plane must not strand the repositories.
		if resticKeys != nil {
			data, err := resticKeys()
			if err != nil {
				return cpbackup.EscrowMaterial{}, fmt.Errorf("read repository passwords: %w", err)
			}
			if len(data) > 0 {
				files[cpbackup.ResticKeysFile] = string(data)
			}
		}
		return cpbackup.EscrowMaterial{MasterKey: key, Files: files}, nil
	}
}

func readMasterKey(masterKeyFilePath string, getenv func(string) string) (string, error) {
	if masterKeyFilePath != "" {
		data, err := os.ReadFile(masterKeyFilePath) //nolint:gosec // path chosen by the control plane at startup
		if err != nil {
			return "", fmt.Errorf("read master key file: %w", err)
		}
		return openMasterKeyMaterial(context.Background(), strings.TrimSpace(string(data)), getenv)
	}
	if v := strings.TrimSpace(getenv("APP_MASTER_KEY")); v != "" {
		return openMasterKeyMaterial(context.Background(), v, getenv)
	}
	return "", errors.New("no master key source is configured")
}

// resticRepositoryPasswords is the escrow copy of every incremental backup repository password.
func resticRepositoryPasswords(ctx context.Context, db *store.DB, secretsManager backup.SecretsResolver) ([]byte, error) {
	targets, err := db.ListBackupTargets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list backup targets: %w", err)
	}
	type entry struct {
		TargetID string `json:"target_id"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	var entries []entry
	for _, t := range targets {
		password, err := secretsManager.Resolve(ctx, store.BackupTargetSecretsKey(t.ID), backup.ResticPasswordKey)
		if errors.Is(err, secrets.ErrValueNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("resolve repository password of %s: %w", t.ID, err)
		}
		entries = append(entries, entry{TargetID: t.ID, Name: t.Name, Password: password})
	}
	if len(entries) == 0 {
		return nil, nil
	}
	// The output only ever goes into the age encrypted escrow bundle.
	return json.MarshalIndent(entries, "", "  ") //nolint:gosec // escrow payload carries the passwords on purpose
}

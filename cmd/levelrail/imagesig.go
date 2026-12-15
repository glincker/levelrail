package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// auditActionImageSignature names the audit row written for every deploy time signature check.
const auditActionImageSignature = "image.signature.checked"

func imageSignatureDeployOptions(ctx context.Context, db *store.DB, logger *slog.Logger, mgr *secrets.Manager) []deploy.Option {
	// ref: 06d91051b43b
	g := newImageSignatureGate(db, logger, os.LookupEnv)
	g.BuildKey = buildKey(ctx, mgr)
	// Every ImageTrigger (auto-update, auto rollback, pipelines, webhooks) uses this gate.
	deploy.SetDefaultImageSignature(g)
	return []deploy.Option{deploy.WithImageSignature(g)}
}

// imageSignatureAPIOption hands the API the same gate so both apply one policy.
func imageSignatureAPIOption(ctx context.Context, db *store.DB, logger *slog.Logger, mgr *secrets.Manager) api.Option {
	g := newImageSignatureGate(db, logger, os.LookupEnv)
	g.BuildKey = buildKey(ctx, mgr)
	return api.WithImageSignatureGate(g)
}

// bootSignaturePolicy reads the env mode and key file; the API holds the parsed key itself.
func bootSignaturePolicy(lookup func(string) (string, bool)) (string, []string) {
	mode, _ := lookup(envImageVerifyMode)
	file, _ := lookup(envImageVerifyKeyFile)
	if file == "" {
		return mode, nil
	}
	data, err := os.ReadFile(file) //nolint:gosec // operator-supplied path from configuration
	if err != nil {
		return mode, nil
	}
	return mode, []string{string(data)}
}

func newImageSignatureGate(db *store.DB, logger *slog.Logger, lookup func(string) (string, bool)) imagesig.Gate {
	settings := runtimesettings.New(db, lookup)
	envMode, envKeys := bootSignaturePolicy(lookup)
	return imagesig.Gate{
		EnvMode: envMode, EnvKeys: envKeys,
		GlobalMode: func(ctx context.Context) string { return settings.String(ctx, runtimesettings.KeyImageSignatureMode) },
		Timeout: func(ctx context.Context) time.Duration {
			return time.Duration(settings.Int(ctx, runtimesettings.KeyPolicySignatureTimeoutSec)) * time.Second
		},
		Policy: func(ctx context.Context, app string) (string, []string, error) {
			projectID := imagesig.ProjectIDFrom(ctx)
			if projectID == "" {
				svc, err := db.GetDesiredService(ctx, app)
				if errors.Is(err, store.ErrServiceNotFound) {
					return "", nil, nil
				}
				if err != nil {
					return "", nil, err
				}
				projectID = svc.ProjectID
			}
			if projectID == "" {
				return "", nil, nil
			}
			p, _, err := db.GetProjectImageSigning(ctx, projectID)
			return p.Mode, p.Keys, err
		},
		Record:       func(ctx context.Context, e imagesig.Event) { recordImageSignature(ctx, db, logger, e) },
		BuildRecords: imageBuildRecords(db),
	}
}

func recordImageSignature(ctx context.Context, db *store.DB, logger *slog.Logger, e imagesig.Event) {
	title := "Image signature " + e.Outcome
	detail := e.Image
	if e.Outcome == imagesig.OutcomeVerified {
		detail += " verified with key " + e.KeyFingerprint
	} else {
		detail += ": " + imagesig.Describe(e.Reason)
	}
	if err := db.AddAppEvent(ctx, store.AppEvent{AppName: e.App, Kind: store.AppEventImageSignature, Title: title, Detail: detail, Keys: []string{e.Outcome}}); err != nil {
		logger.Warn("image signature: record app event failed", slog.String("app", e.App), slog.String("error", err.Error()))
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	body, _ := json.Marshal(map[string]string{"app": e.App, "image": e.Image, "digest": e.Digest, "mode": e.Mode,
		"outcome": e.Outcome, "reason": e.Reason, "key_fingerprint": e.KeyFingerprint})
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "imagesig", ActorName: "image signature check", Ability: "deploy",
		Method: "POST", Path: "/api/v1/apps/" + strings.TrimSpace(e.App) + "/deploys", StatusCode: 200,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: auditActionImageSignature, Detail: string(body),
	}
	if err := db.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		logger.Warn("image signature: audit write failed", slog.String("app", e.App), slog.String("error", err.Error()))
	}
}

// signatureCtx falls back to a background context when the process one is unset.
func signatureCtx(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

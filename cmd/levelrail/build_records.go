package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/buildrecord"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// buildRecordWiring signs remote and local build results and gates deploys on them; the gate is always installed, the recorder needs a secrets store.
func buildRecordWiring(ctx context.Context, logger *slog.Logger, db *store.DB, mgr *secrets.Manager) (build.RouterOption, []deploy.Option) {
	st := buildrecord.DBStore{DB: db}
	if mgr == nil {
		return nil, []deploy.Option{deploy.WithBuildGate(installGate(db, &buildrecord.Gate{Store: st, Policy: buildPolicy(db)}))}
	}
	signer, err := buildrecord.LoadOrCreateSigner(ctx, mgr)
	if err != nil {
		logger.Error("build records: signing key unavailable, personal builders stay blocked", slog.String("error", err.Error()))
		return nil, []deploy.Option{deploy.WithBuildGate(installGate(db, &buildrecord.Gate{Store: st, Policy: buildPolicy(db)}))}
	}
	recorder := signingRecorder(db, st, signer)
	return build.WithRouterRecorder(recorder), []deploy.Option{deploy.WithBuildGate(installGate(db, &buildrecord.Gate{Signer: signer, Store: st, Policy: buildPolicy(db)})), deploy.WithLocalBuildRecorder(recorder)}
}

func signingRecorder(db *store.DB, st buildrecord.DBStore, signer *buildrecord.Signer) build.RecordSigner {
	return func(ctx context.Context, in build.RecordInput) (string, error) {
		claims := buildrecord.Claims{
			App: in.App, Repo: in.Ref, Digest: in.Digest, BuilderNodeID: in.BuilderNode,
			BuilderTrust: in.BuilderTrust, SourceRef: sourceRefOfTag(in.Tag), IssuedAt: time.Now().UTC(),
		}
		if env, err := db.EnvironmentOfApp(ctx, in.App); err == nil && env != nil {
			claims.Environment = env.Name
		}
		signed, err := signer.Sign(claims)
		if err != nil {
			return "", err
		}
		id := signed.Claims.Nonce
		return id, st.SaveRecord(ctx, id, in.App, signed)
	}
}

// installGate also vets every image written as desired state, so promote, rollback and redeploy cannot skip the checks.
func installGate(db *store.DB, g *buildrecord.Gate) *buildrecord.Gate {
	db.SetDesiredImageGuard(g.CheckImage)
	return g
}

func sourceRefOfTag(tag string) string {
	if _, t, err := build.SplitRef(tag); err == nil {
		return t
	}
	return ""
}

func buildPolicy(db *store.DB) func(ctx context.Context, app string) (buildrecord.Policy, error) {
	settings := runtimesettings.New(db, os.LookupEnv)
	return func(ctx context.Context, app string) (buildrecord.Policy, error) {
		pol := buildrecord.Policy{PersonalInProd: settings.Bool(ctx, api.KeyBuildPersonalInProduction)}
		env, err := db.EnvironmentOfApp(ctx, app)
		if err != nil || env == nil {
			return pol, err
		}
		pol.EnvKind, pol.EnvName = env.Kind, env.Name
		if allowed, err := db.GetEnvironmentBuilders(ctx, env.ID); err == nil {
			pol.Allowed = allowed
		}
		return pol, nil
	}
}

// buildKey returns the control plane public key build records are checked with, loaded lazily so a transient secrets error heals; only a success is cached.
func buildKey(ctx context.Context, mgr *secrets.Manager) func() ed25519.PublicKey {
	var mu sync.Mutex
	var cached ed25519.PublicKey
	return func() ed25519.PublicKey {
		if mgr == nil {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if cached != nil {
			return cached
		}
		signer, err := buildrecord.LoadOrCreateSigner(ctx, mgr)
		if err != nil {
			return nil
		}
		cached = signer.PublicKey()
		return cached
	}
}

// imageBuildRecords looks a built image up by digest first, then by its exact reference.
func imageBuildRecords(db *store.DB) func(ctx context.Context, image, digest string) (buildrecord.Signed, bool, error) {
	st := buildrecord.DBStore{DB: db}
	return func(ctx context.Context, image, digest string) (buildrecord.Signed, bool, error) {
		var rec buildrecord.Signed
		var err error
		if digest != "" {
			_, rec, err = st.RecordByDigest(ctx, digest)
		} else {
			_, rec, err = st.RecordByRepo(ctx, image)
		}
		if errors.Is(err, buildrecord.ErrNoRecord) {
			return buildrecord.Signed{}, false, nil
		}
		return rec, err == nil, err
	}
}

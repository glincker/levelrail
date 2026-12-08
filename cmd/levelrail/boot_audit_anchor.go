package main

import (
	"context"
	"errors"
	"log/slog"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/auditanchor"
	"github.com/glincker/levelrail/internal/secrets"
)

// loadAnchorSigner returns nil without a master key or on a key error, so anchors stay exported unsigned.
func loadAnchorSigner(ctx context.Context, logger *slog.Logger, mgr *secrets.Manager, rt *api.Router) *auditanchor.Signer {
	// ref: 459a0dbeca45
	if mgr == nil {
		return nil
	}
	sg, err := auditanchor.LoadOrCreateSigner(ctx, anchorKeyStore{mgr: mgr})
	if err != nil {
		logger.Error("audit anchor: signing key unavailable, anchors are exported unsigned", slog.String("error", err.Error()))
		return nil
	}
	rt.SetAnchorKey(sg.Info())
	rt.SetDeployReceiptSigner(sg)
	return sg
}

// anchorKeyStore keeps the anchor key in the control plane secrets namespace,
// so the auditanchor package does not depend on the secrets stack.
type anchorKeyStore struct{ mgr *secrets.Manager }

var anchorKeyService = secrets.ControlPlaneService("audit-anchor")

func (s anchorKeyStore) Resolve(ctx context.Context, name string) (string, error) {
	v, err := s.mgr.Resolve(ctx, anchorKeyService, name)
	if errors.Is(err, secrets.ErrValueNotFound) {
		return "", auditanchor.ErrKeyNotFound
	}
	return v, err
}

func (s anchorKeyStore) SetValue(ctx context.Context, name, plaintext string) error {
	return s.mgr.SetValue(ctx, anchorKeyService, name, plaintext)
}

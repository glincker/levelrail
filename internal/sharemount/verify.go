package sharemount

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	verifyVolumePrefix = volumeNamePrefix + "test-"
	verifyRemoveWait   = 30 * time.Second
)

// ErrCannotVerify means this node or setup cannot try a real mount.
var ErrCannotVerify = errors.New("sharemount: cannot try a mount here")

// Verify mounts share on rt's node under a throwaway volume and removes it,
// so a wrong path, rule or password shows before any app depends on it.
func (s *Service) Verify(ctx context.Context, rt docker.Runtime, share store.NetworkShare) error {
	ensurer, canMount := rt.(docker.ShareVolumeEnsurer)
	remover, canRemove := rt.(docker.VolumeRemover)
	if !canMount || !canRemove || (share.Protocol == store.NetworkShareProtocolCIFS && s.secrets == nil) {
		return ErrCannotVerify
	}
	opts, password, err := s.driverOpts(ctx, share, share.RemotePath)
	if err != nil {
		return err
	}
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Errorf("sharemount: test volume name: %w", err)
	}
	name := verifyVolumePrefix + hex.EncodeToString(suffix[:])
	if err := ensurer.EnsureShareVolume(ctx, docker.ShareVolume{Name: name, DriverOpts: opts, Address: Address(share)}); err != nil {
		return errors.New(Explain(share.Protocol, share.Host, scrub(err.Error(), password)))
	}
	rmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), verifyRemoveWait)
	defer cancel()
	if err := remover.RemoveVolume(rmCtx, name); err != nil {
		return fmt.Errorf("sharemount: remove test volume %q: %w", name, err)
	}
	return nil
}

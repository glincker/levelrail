package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// preDeployHistory is the store surface that lets block mode recognise a release it already ran.
type preDeployHistory interface {
	RecordPreDeployRun(ctx context.Context, service, releaseID, commandHash string) error
	HasPreDeployRun(ctx context.Context, service, releaseID, commandHash string) (bool, error)
	ReleaseIDPreviouslyServed(ctx context.Context, service, releaseID string) (bool, error)
}

var errPreDeploySkipped = errors.New("pre-deploy command skipped by the migration safety check")

func commandHash(command string) string {
	// ref: 5cfc385875a5
	sum := sha256.Sum256([]byte(command))
	return hex.EncodeToString(sum[:])
}

// releaseIDs names the exact content of a container: its image ID and a digest pinned ref. A bare tag
// is never an identity.
func (c *Controller) releaseIDs(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) []string {
	var ids []string
	id := state.ImageID
	if id == "" {
		want, err := c.expectedImageID(ctx, desired)
		if err != nil {
			slog.Warn("reconcile: image identity unknown for the pre-deploy check", slog.String("service", c.serviceName), slog.String("error", err.Error()))
		}
		id = want
	}
	if id != "" {
		ids = append(ids, id)
	}
	if docker.ImageDigestOf(desired.Image) != "" {
		ids = append(ids, desired.Image)
	}
	return ids
}

// vetPreDeploy applies the check to a pre-deploy command. A refusal is lifted only for a release that
// served here: the same command runs again (rollback, crash or host recovery), any other command is
// skipped so the release still comes up. skip means do not run it.
func (c *Controller) vetPreDeploy(ctx context.Context, ids []string, command string) (notice string, skip bool, err error) {
	notice, err = c.preDeployCheck(ctx, command)
	if err == nil {
		return notice, false, nil
	}
	history, ok := c.store.(preDeployHistory)
	if !ok {
		return notice, false, err
	}
	served, ran := false, false
	for _, id := range ids {
		s, serr := history.ReleaseIDPreviouslyServed(ctx, c.serviceName, id)
		r, rerr := history.HasPreDeployRun(ctx, c.serviceName, id, commandHash(command))
		if joined := errors.Join(serr, rerr); joined != nil {
			return notice, false, errors.Join(err, joined)
		}
		served = served || s
		ran = ran || (s && r)
	}
	switch {
	case ran:
		return notice + "not blocked: this command already ran for this served release\n", false, nil
	case served:
		return notice + fmt.Sprintf("not run: %v. This release served before but not with this command, so it starts without it.\n", err), true, nil
	}
	return notice, false, err
}

func (c *Controller) rememberPreDeploy(ctx context.Context, ids []string, command string) {
	history, ok := c.store.(preDeployHistory)
	if !ok {
		return
	}
	for _, id := range ids {
		if err := history.RecordPreDeployRun(ctx, c.serviceName, id, commandHash(command)); err != nil {
			slog.Warn("reconcile: pre-deploy run not remembered, block mode may refuse to re-run it", slog.String("service", c.serviceName), slog.String("error", err.Error()))
		}
	}
}

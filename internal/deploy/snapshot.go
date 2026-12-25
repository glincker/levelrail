package deploy

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
)

// ErrSnapshotRequired marks a deploy stopped because the app requires a pre-deploy snapshot and none could be taken.
var ErrSnapshotRequired = errors.New("pre-deploy snapshot failed and this app requires one")

// ErrReleaseChanged marks a deploy stopped because a newer deploy, a freeze or a protection landed while its snapshot ran.
var ErrReleaseChanged = errors.New("the app changed while this deploy was waiting, nothing was deployed")

// ErrNewerRelease is ErrReleaseChanged for an app whose image another deploy already replaced.
var ErrNewerRelease = fmt.Errorf("%w: another deploy is already live, check it and deploy again", ErrReleaseChanged)

// SnapshotHook backs up an app's data right before a new release goes live. An error stops the deploy
// and the previous release keeps serving. finish links the snapshots to the saved attempt; an empty
// attempt id only cleans up. It is never nil when err is nil.
type SnapshotHook interface {
	BeforeRelease(ctx context.Context, app, attemptID string) (finish func(ctx context.Context, attemptID string), err error)
}

// defaultSnapshot is the process-wide hook, so no build, pipeline or trigger can skip the policy by omission.
var defaultSnapshot atomic.Pointer[SnapshotHook]

// SetDefaultSnapshot installs the hook used wherever none is set explicitly; nil removes it.
func SetDefaultSnapshot(h SnapshotHook) {
	if h == nil {
		defaultSnapshot.Store(nil)
		return
	}
	defaultSnapshot.Store(&h)
}

// WithSnapshot sets the hook this pipeline runs before saving a release.
func WithSnapshot(h SnapshotHook) Option {
	return func(p *Pipeline) { p.snapshot = h }
}

func beforeRelease(ctx context.Context, h SnapshotHook, app, attemptID string) (func(context.Context, string), error) {
	if h == nil {
		if d := defaultSnapshot.Load(); d != nil {
			h = *d
		}
	}
	if h == nil {
		return func(context.Context, string) {}, nil
	}
	return h.BeforeRelease(ctx, app, attemptID)
}

// snapshotBeforeSave runs the hook for a build that is about to go live. A preview has its own
// data, and a build the publish lock holds changes nothing yet, unless it is a trial, which starts anyway.
func (p *Pipeline) snapshotBeforeSave(ctx context.Context, req Request, locked bool) error {
	if req.Preview || (locked && !req.Candidate) {
		return nil
	}
	finish, err := beforeRelease(ctx, p.snapshot, req.ServiceName, req.AttemptID)
	if err != nil {
		return err
	}
	finish(ctx, req.AttemptID)
	return nil
}

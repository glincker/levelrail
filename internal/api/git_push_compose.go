package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

type composeBuildTeeKey struct{}

// withComposeBuildTee also sends the build output of a compose deploy to fn.
func withComposeBuildTee(ctx context.Context, fn func(build.ProgressEvent)) context.Context {
	return context.WithValue(ctx, composeBuildTeeKey{}, fn)
}

func composeBuildTee(ctx context.Context) func(build.ProgressEvent) {
	fn, _ := ctx.Value(composeBuildTeeKey{}).(func(build.ProgressEvent))
	return fn
}

// connectedComposePath is the compose file named by the app's connected repository, or empty.
func (rt *Router) connectedComposePath(ctx context.Context, name string) string {
	if rt.gitSources == nil {
		return ""
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || gs == nil {
		return ""
	}
	return gs.ComposePath
}

// composePushSource describes the pushed commit as a compose source. The path comes from the
// connected repository when there is one, else from the usual file names in the commit.
func (rt *Router) composePushSource(ctx context.Context, name, branch string, commit *object.Commit) (store.GitSource, error) {
	gs := store.GitSource{ServiceName: name, RepoURL: gitPushMirrorURL(name), Branch: branch, ComposePath: rt.connectedComposePath(ctx, name)}
	if gs.ComposePath != "" {
		return gs, nil
	}
	tree, err := commit.Tree()
	if err != nil {
		return gs, fmt.Errorf("read the pushed commit: %w", err)
	}
	for _, n := range composeUploadFileNames {
		if _, err := tree.File(n); err == nil {
			gs.ComposePath = n
			return gs, nil
		}
	}
	return gs, fmt.Errorf("no compose file at the top of the repository, looked for %s", strings.Join(composeUploadFileNames, ", "))
}

func pushCommitMeta(ctx context.Context, branch string, c *object.Commit) context.Context {
	return context.WithValue(ctx, commitMetaKey{}, commitMeta{Branch: branch, Message: pushCommitSubject(c.Message), Author: c.Author.Name})
}

// deployComposePush is deployGitPush for a compose app. It has no caller, so it runs the same
// path and limits as a push from a connected repository.
func (rt *Router) deployComposePush(ctx context.Context, ws *pushStream, name string, plan *gitPushPlan, timeout time.Duration) string {
	hash := plan.cmd.New.String()
	short := webhookShortSHA(hash)
	gs, err := rt.composePushSource(ctx, name, plan.branch, plan.commit)
	if err != nil {
		ws.say("Cannot deploy: " + err.Error())
		return "no compose file in the pushed commit"
	}
	if handled, msg, parked := rt.holdGitPush(ctx, name, plan, gs.ComposePath); handled {
		ws.say(msg)
		if !parked {
			return "the push could not be parked for approval"
		}
		return ""
	}

	rt.buildStartMu.Lock()
	if rt.deploySafety != nil && rt.deployBlocker(ctx, name) || rt.hasRunningDeployAttempt(ctx, name) {
		rt.buildStartMu.Unlock()
		ws.say("A deploy for this app is already running or queued. Push again when it finishes.")
		return "another deploy is running"
	}
	dctx := pushCommitMeta(context.WithoutCancel(ctx), plan.branch, plan.commit)
	id, ok := rt.saveComposeAttempt(dctx, name, hash, store.DeployAttemptSourceGitPush)
	rt.buildStartMu.Unlock()
	if !ok {
		ws.say("The deploy could not be recorded. Push again later.")
		return "internal error"
	}
	ws.say(fmt.Sprintf("Received commit %s on %s, deploying %s.", short, plan.branch, path.Clean(gs.ComposePath)))
	if id != "" {
		ws.say("Deploy " + id + " is also visible in the dashboard.")
	}
	dctx = withComposeBuildTee(dctx, func(ev build.ProgressEvent) {
		switch {
		case ev.Log != "":
			ws.say(ev.Log)
		case ev.Error != "":
			ws.say("error: " + ev.Error)
		}
	})

	type outcome struct {
		msg string
		err error
	}
	done := make(chan outcome, 1)
	rt.shutdown.deploys.Add(1)
	go func() {
		defer rt.shutdown.deploys.Done()
		msg, err := rt.runComposePush(dctx, name, id, gs, hash)
		if err == nil {
			if serr := plan.repo.Storer.SetReference(plumbing.NewHashReference(plan.cmd.Name, plan.cmd.New)); serr != nil {
				rt.logger.Error("api: git push: advance ref failed", slog.String("name", name), slog.String("error", serr.Error()))
			}
		}
		done <- outcome{msg, err}
	}()

	select {
	case out := <-done:
		if out.err != nil {
			ws.say("Deploy failed: " + out.err.Error())
			ws.say("The services keep running as they were. Fix the problem and push again.")
			return "deploy failed, the previous release is still running"
		}
		ws.say("Deploy succeeded: " + out.msg)
		return ""
	case <-time.After(timeout):
		ws.say("Still deploying after " + timeout.String() + ". The deploy continues, follow it in the dashboard.")
		return "timed out waiting for the deploy, it may still finish"
	case <-ctx.Done():
		return "client disconnected"
	}
}

// runComposePush deploys gs at hash inside attempt id, which the caller saved, and settles that attempt.
func (rt *Router) runComposePush(ctx context.Context, name, id string, gs store.GitSource, hash string) (string, error) {
	if id != "" {
		defer rt.drainAfterFinish(context.WithoutCancel(ctx), id)
		defer rt.ownAttempt(id)()
		rt.cancels.Register(id)
	}
	msg, err := rt.applyComposePush(ctx, name, id, gs, hash)
	switch {
	case err == nil:
		rt.finishComposeAttempt(ctx, id, store.DeployAttemptStatusSucceeded, "")
	case !rt.finishCanceled(ctx, id, err):
		rt.finishComposeAttempt(ctx, id, store.DeployAttemptStatusFailed, err.Error())
	}
	return msg, err
}

// applyComposePush runs the deploy inside attempt id and leaves settling it to the caller.
func (rt *Router) applyComposePush(ctx context.Context, name, id string, gs store.GitSource, hash string) (string, error) {
	// An empty id must still count as adopted: this deploy is never put in the queue.
	if id == "" {
		if _, msg, refused := rt.refuseComposeReplay(ctx, name); refused {
			return "", errors.New(strings.TrimSpace(msg))
		}
		status, msg, _ := rt.runComposeGitDeployLocked(ctx, name, gs, hash, hash, nil)
		if status >= http.StatusBadRequest {
			return "", errors.New(strings.TrimSpace(msg))
		}
		return msg, nil
	}
	status, msg := rt.deployComposeFromGitSource(withAdoptedAttempt(ctx, id), name, gs, hash, hash, nil, store.DeployAttemptSourceGitPush)
	msg = strings.TrimSpace(msg)
	if status >= http.StatusBadRequest {
		return "", errors.New(msg)
	}
	return msg, nil
}

// replayComposePush deploys an approved or released push of a compose app inside its held attempt a.
func (rt *Router) replayComposePush(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest, repo *git.Repository, commit *object.Commit) error {
	// The path comes from the hold, never from the connected repository, which may have changed since.
	gs := store.GitSource{ServiceName: a.ServiceName, RepoURL: gitPushMirrorURL(a.ServiceName), Branch: req.Branch, ComposePath: req.ComposePath}
	ctx = withPinnedProfiles(ctx, req.Profiles)
	if _, err := rt.applyComposePush(pushCommitMeta(ctx, req.Branch, commit), a.ServiceName, a.ID, gs, req.CommitSHA); err != nil {
		return err
	}
	// Marked first, so a restart in between still advances the branch.
	rt.markReplayDone(context.WithoutCancel(ctx), a.ID)
	if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(req.Branch), commit.Hash)); err != nil {
		rt.logger.Error("api: git push: advance ref failed", slog.String("name", a.ServiceName), slog.String("error", err.Error()))
	}
	return nil
}

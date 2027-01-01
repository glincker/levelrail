package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/store"
)

// TriggerScheduledDeploy deploys serviceName's git source at the latest commit on branch, which may differ from gs.Branch.
// Called only by the scheduler, so it returns a plain error.
func (rt *Router) TriggerScheduledDeploy(ctx context.Context, serviceName, branch string) (string, error) {
	return rt.triggerGitDeploy(ctx, serviceName, branch, store.DeployAttemptSourceSchedule)
}

type gitDeployActorKey struct{}

// withGitDeployActor records who started a git deploy so a protected hold is filed under them, not the system.
func withGitDeployActor(ctx context.Context, actor ApprovalActor) context.Context {
	return context.WithValue(ctx, gitDeployActorKey{}, actor)
}

func gitDeployActorFrom(ctx context.Context) (ApprovalActor, bool) {
	a, ok := ctx.Value(gitDeployActorKey{}).(ApprovalActor)
	return a, ok && a.ID != ""
}

// withRequestActor stamps the caller of r on ctx; false means no principal could be resolved.
func (rt *Router) withRequestActor(ctx context.Context, r *http.Request) (context.Context, bool) {
	typ, id, name, ok := rt.currentActor(r)
	if !ok {
		return ctx, false
	}
	return withGitDeployActor(ctx, ApprovalActor{Type: typ, ID: id, Name: name}), true
}

// triggerGitDeploy deploys the latest commit on branch, recording the attempt under source.
func (rt *Router) triggerGitDeploy(ctx context.Context, serviceName, branch, source string) (string, error) {
	gs, err := rt.gitSources.GetGitSource(ctx, serviceName)
	if err != nil {
		if errors.Is(err, store.ErrGitSourceNotFound) {
			return "", fmt.Errorf("no git source connected for %q", serviceName)
		}
		return "", fmt.Errorf("load git source for %q: %w", serviceName, err)
	}

	token, err := rt.resolveGitSourceDeployToken(ctx, serviceName)
	if err != nil {
		text := gitErrorText(fmt.Errorf("resolve deploy token for %q: %w", serviceName, err), gs.RepoURL, "")
		rt.recordUnstartedDeploy(ctx, serviceName, source, text)
		return "", errors.New(text)
	}

	commit := gitCommitFrom(ctx)
	var sha string
	if commit != nil && commit.pin != "" {
		sha = commit.pin
	} else {
		sha, err = rt.resolveBranchSHA(rt.gitAuthCtx(ctx, serviceName, gs.RepoURL), gs.RepoURL, branch, token)
	}
	if err != nil {
		missing := errors.Is(err, errRemoteBranchNotFound)
		err = fmt.Errorf("resolve latest commit for %q@%q: %w", serviceName, branch, err)
		text := gitErrorText(err, gs.RepoURL, token)
		if missing {
			rt.recordMissingBranch(ctx, serviceName, branch, source)
		} else {
			rt.recordUnstartedDeploy(ctx, serviceName, source, text)
		}
		return "", errors.New(text)
	}

	if commit != nil {
		commit.sha = sha
	}
	ctx = withRefBranch(ctx, branch)
	targeted := *gs
	targeted.Branch = branch
	gated := ciGateApplies(targeted, sha)
	// A gated deploy takes its holds after CI passes, so a replay never skips the CI verdict.
	if !gated {
		if held, msg, herr := rt.holdGitDeploy(ctx, serviceName, branch, sha, source); held {
			return msg, herr
		}
	}
	if gated {
		status, message := rt.startGatedBranchDeploy(ctx, serviceName, targeted, sha, source)
		if status >= http.StatusBadRequest {
			return "", errors.New(strings.TrimSpace(message))
		}
		return strings.TrimSpace(message), nil
	}
	status, message := rt.deployFromGitSourceAs(ctx, serviceName, targeted, sha, sha, rt.nextOrder(ctx, serviceName, sha, "", time.Time{}), source)
	if err := gitDeployError(status, message); err != nil {
		return "", err
	}
	return strings.TrimSpace(message), nil
}

// holdGitDeploy applies the owner gates (freeze, then protected environment) to a git deploy, so approvals
// and freeze releases replay it through the normal path. The hold is filed under the person who started it.
func (rt *Router) holdGitDeploy(ctx context.Context, name, branch, sha, source string) (bool, string, error) {
	hr := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: sha, CommitLabel: sha, CommitSHA: sha, Branch: branch, BuildArgs: extraBuildArgsFrom(ctx), FreezeNote: freezeOverrideNoteFrom(ctx)}
	if source == store.DeployAttemptSourceSchedule {
		// Nobody is watching a schedule fire, so an unreadable freeze blocks it.
		if _, _, err := rt.freezeCheck(ctx, name); err != nil {
			return true, "", err
		}
	}
	if held, msg := rt.holdIfFrozen(ctx, name, hr, name+":"+sha, source); held {
		if strings.HasPrefix(msg, "refused:") {
			return true, "", errors.New(strings.TrimSpace(msg))
		}
		return true, strings.TrimSpace(msg), nil
	}
	return rt.holdGitProtected(ctx, name, hr, sha, source)
}

// holdGitProtected applies only the protected environment gate, filed under the ctx actor and origin.
func (rt *Router) holdGitProtected(ctx context.Context, name string, hr deploy.HeldRequest, sha, source string) (bool, string, error) {
	actor, ok := gitDeployActorFrom(ctx)
	if !ok {
		if source != store.DeployAttemptSourceSchedule && source != store.DeployAttemptSourceWebhook && source != store.DeployAttemptSourcePoll {
			// A person started this, so a system requester would skip the separate-approver rule.
			if _, protected, perr := rt.protectedEnvironmentOf(ctx, name); perr != nil || protected {
				return true, "", errors.New("deploy approval needs to know who started this deploy")
			}
		}
		actor = SystemApprovalActor
	}
	handled, status, msg := rt.holdIfProtected(ctx, name, hr, name+":"+sha, source, actor)
	if !handled {
		return false, "", nil
	}
	if status >= http.StatusBadRequest {
		return true, "", errors.New(strings.TrimSpace(msg))
	}
	return true, strings.TrimSpace(msg), nil
}

const errCodeBranchNotFound = "branch_not_found"

func missingBranchMessage(branch string) string {
	return fmt.Sprintf("branch %q was not found on the repository", branch)
}

// gitErrorText is err fit to store and show: no repository credentials, no token.
func gitErrorText(err error, repoURL, token string) string {
	msg := err.Error()
	if repoURL != "" {
		msg = strings.ReplaceAll(msg, repoURL, redactURLCredentials(repoURL))
	}
	return envredact.Secrets(msg, token)
}

// recordUnstartedDeploy leaves a failed deploy for one that ended before a commit was known.
func (rt *Router) recordUnstartedDeploy(ctx context.Context, name, source, reason string) {
	ctx = context.WithoutCancel(ctx)
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		rt.logger.Error("api: record unstarted deploy: load app failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	rt.recordEndedAttempt(ctx, *svc, svc.Image, source, store.DeployAttemptStatusFailed, "", reason)
}

// recordMissingBranch leaves a failed deploy for a branch the remote does not have.
func (rt *Router) recordMissingBranch(ctx context.Context, name, branch, source string) {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		rt.logger.Error("api: record missing branch: load app failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	rt.recordEndedAttempt(ctx, *svc, svc.Image, source, store.DeployAttemptStatusFailed, errCodeBranchNotFound, missingBranchMessage(branch))
}

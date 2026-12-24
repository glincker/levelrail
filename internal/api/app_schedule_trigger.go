package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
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
		return "", fmt.Errorf("resolve deploy token for %q: %w", serviceName, err)
	}

	sha, err := rt.resolveBranchSHA(rt.gitAuthCtx(ctx, serviceName, gs.RepoURL), gs.RepoURL, branch, token)
	if err != nil {
		return "", fmt.Errorf("resolve latest commit for %q@%q: %w", serviceName, branch, err)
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
	message = strings.TrimSpace(message)
	if status >= http.StatusBadRequest {
		if message == "" {
			message = fmt.Sprintf("deploy failed with status %d", status)
		}
		return "", errors.New(message)
	}
	return message, nil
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

package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/store"
)

// recoveryBuildError marks a deploy a plain rerun is unlikely to fix.
const recoveryBuildError = "build_error"

// recoveryBuiltSources are the deploys the build retry route can run again from git.
var recoveryBuiltSources = []string{
	store.DeployAttemptSourceWebhook, store.DeployAttemptSourceGitPush, store.DeployAttemptSourceManual,
	store.DeployAttemptSourcePoll, store.DeployAttemptSourceSchedule, store.DeployAttemptSourcePRComment,
}

// recoveryOutageDeploy reports whether the failure came from outside the app, so running it again can work.
func (rt *Router) recoveryOutageDeploy(a store.DeployAttempt) bool {
	// ref: 85d6ed83b2f1
	if a.Reason == store.DeployReasonInterrupted || a.Reason == store.DeployReasonOrphaned {
		return true
	}
	f, ok := failure.Classify(attemptFailureInput(a, rt.failingStep(a.ID)), failureOptions())
	return ok && (failure.AutoRetryAllowed(f.Code) || f.Code == failure.CodeImagePullFailed || f.Code == failure.CodeSourceFetchFailed)
}

// recoveryDeployList lists apps whose newest deploy failed in the window, so a newer attempt hides the failure.
func (rt *Router) recoveryDeployList(ctx context.Context, s *recoveryScope) ([]recoveryItem, bool, error) {
	failed, err := rt.deployAttempts.ListFailedDeploysSince(ctx, s.since)
	if err != nil {
		return nil, false, err
	}
	rows := map[string]store.DeployAttempt{}
	var items []recoveryItem
	for _, f := range failed {
		a := f.Attempt
		app := a.ServiceName
		switch a.Source {
		case store.DeployAttemptSourceRestart, store.DeployAttemptSourceStart, store.DeployAttemptSourceStop:
			continue
		}
		if !s.has(a.StartedAt) || (s.app != "" && app != s.app) || !s.canApp(app) {
			continue
		}
		name := app
		if a.Branch != "" {
			name += " (" + strings.TrimPrefix(a.Branch, "refs/heads/") + ")"
		}
		rows[a.ID] = a
		items = append(items, recoveryItem{Kind: recoveryKindDeploy, ID: a.ID, App: app, Name: name, Status: a.Status,
			FailedAt: a.StartedAt.UTC(), Failure: recoveryFailure(a.Error, "the deploy failed"), Failures: 1, SideEffects: []string{recoveryDeploys}})
	}
	items, more := newestRecoveryItems(items)
	for i := range items {
		if err := rt.recoveryDeployAnswer(ctx, s, &items[i], rows[items[i].ID]); err != nil {
			return nil, false, err
		}
	}
	return items, more, nil
}

// recoveryDeployAnswer applies the build retry route's refusals. Freeze and approval hold the rerun there.
func (rt *Router) recoveryDeployAnswer(ctx context.Context, s *recoveryScope, it *recoveryItem, a store.DeployAttempt) error {
	if !slices.Contains(recoveryBuiltSources, a.Source) {
		it.block(recoveryUnavailable, "this deploy did not build from git, redeploy it from the app page")
		return nil
	}
	_, err := rt.gitSources.GetGitSource(ctx, it.App)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		it.block(recoveryUnavailable, "this app has no connected git source to rebuild from")
		return nil
	}
	if err != nil {
		return fmt.Errorf("git source of %q: %w", it.App, err)
	}
	if s.services[it.App].Suspended {
		it.block(recoveryDisabled, "the app is stopped")
		return nil
	}
	if why := rt.appProtectedReason(ctx, it.App); why != "" {
		it.block(recoveryUnavailable, "the app is protected: "+why)
		return nil
	}
	it.CanRerun = true
	if err := s.permit(ctx, it, AbilityDeploy, appRef(it.App)); err != nil || !it.CanRerun {
		return err
	}
	if !rt.recoveryOutageDeploy(a) {
		it.NeedsPick, it.PickReasons = true, []string{recoveryBuildError}
		it.PickText = "a plain rerun is unlikely to fix this, check the error first"
	}
	return nil
}

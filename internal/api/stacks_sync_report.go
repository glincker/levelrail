package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// stackSyncStatusMax keeps the description inside every forge's limit.
const stackSyncStatusMax = 140

// stackSyncOutcome maps a sync result to a commit status state and text.
// Descriptions carry counts and stable codes, never repository content.
func stackSyncOutcome(st store.StackSyncStatus) (state, desc string) {
	// ref: 7eb169101789
	switch {
	case st.Code != "":
		return pipeline.ReportFailure, "sync failed: " + st.Code
	case st.Pending:
		c := st.Counts
		return pipeline.ReportPending, fmt.Sprintf("%d to create, %d to update, %d to delete", c["create"], c["update"], c["delete"])
	case st.AppliedSHA == st.LastSHA && st.Revision > 0:
		return pipeline.ReportSuccess, fmt.Sprintf("applied as revision %d", st.Revision)
	}
	return pipeline.ReportSuccess, "no changes"
}

// reportStackSync posts the sync outcome as a commit status. It runs only when
// the commit or the outcome changed, and never affects the sync itself.
func (rt *Router) reportStackSync(ctx context.Context, rec store.StackSyncRecord, prev, st store.StackSyncStatus) {
	if !gitStatusEnabled() || rt.gitSources == nil {
		return
	}
	if rt.runtimeSettings != nil && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyStackSyncReportStatus) {
		return
	}
	state, desc := stackSyncOutcome(st)
	if prevState, _ := stackSyncOutcome(prev); prev.LastSHA == st.LastSHA && prevState == state {
		return
	}
	// A credential_ref app lends its connection; otherwise only the GitHub App can match the repo URL.
	gs := &store.GitSource{RepoURL: rec.Config.RepoURL, AppAuth: true}
	if name := strings.TrimPrefix(rec.Config.CredentialRef, "app:"); rec.Config.CredentialRef != "" {
		if app, err := rt.gitSources.GetGitSource(ctx, name); err == nil && app != nil && sameRepo(app.RepoURL, rec.Config.RepoURL) {
			gs = app
		}
	}
	f, err := rt.resolveStatusForge(ctx, gs)
	if errors.Is(err, errNoForge) {
		return
	}
	if err == nil {
		target := rt.dashboardLink(ctx, "/stacks/"+rec.StackName)
		err = f.postStatus(ctx, st.LastSHA, state, target, truncateStatusDescription(desc, stackSyncStatusMax), "levelrail/stack-sync/"+rec.StackName)
	}
	if err != nil {
		rt.logger.Warn("stack sync status not posted", slog.String("stack", rec.StackName), slog.String("error", describeForgeError(err)))
	}
}

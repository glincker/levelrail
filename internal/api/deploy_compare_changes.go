package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

const (
	envCompareMaxPackages     = "APP_DEPLOY_COMPARE_MAX_PACKAGES"
	defaultCompareMaxPackages = 200
	buildRunsForSize          = 500
)

// Package states: ok has a real diff; the others say why there is none.
const (
	comparePackagesOK         = "ok"
	comparePackagesNotScanned = "not_scanned"
	comparePackagesOff        = "unavailable"
)

type deployComparePackages struct {
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
	supplychain.PackageDiff
}

type deployCompareImageSize struct {
	FromBytes  int64  `json:"from_bytes"`
	ToBytes    int64  `json:"to_bytes"`
	DeltaBytes int64  `json:"delta_bytes"`
	Note       string `json:"note,omitempty"`
}

// deployCompareChanges is the "what changed" extra of a compare response.
type deployCompareChanges struct {
	Packages   deployComparePackages   `json:"packages"`
	ImageSize  *deployCompareImageSize `json:"image_size,omitempty"`
	Migrations []string                `json:"migrations"`
}

// compareChanges diffs packages and image size of two attempts and lists migration warnings.
// from and to may be nil, for a side with no recorded attempt (a pending image).
func (rt *Router) compareChanges(ctx context.Context, app string, from, to *store.DeployAttempt, commits []repolayout.Commit) deployCompareChanges {
	// ref: 2606be6529dd
	return deployCompareChanges{
		Packages:   rt.comparePackages(ctx, app, from, to),
		ImageSize:  rt.compareImageSize(ctx, app, from, to),
		Migrations: rt.migrationWarnings(ctx, app, commits),
	}
}

func (rt *Router) comparePackages(ctx context.Context, app string, from, to *store.DeployAttempt) deployComparePackages {
	if rt.supplyChain == nil {
		return deployComparePackages{State: comparePackagesOff, Note: "Supply chain scanning is not enabled on this server."}
	}
	if from == nil || to == nil {
		return deployComparePackages{State: comparePackagesNotScanned, Note: "A package list exists only for a finished deploy."}
	}
	fromPkgs, ok := rt.sbomPackages(ctx, app, from.ID)
	toPkgs, ok2 := rt.sbomPackages(ctx, app, to.ID)
	if !ok || !ok2 {
		which := "the earlier deploy"
		if ok {
			which = "the newer deploy"
		}
		return deployComparePackages{State: comparePackagesNotScanned, Note: "No package list was recorded for " + which + ", so packages cannot be compared."}
	}
	return deployComparePackages{State: comparePackagesOK, PackageDiff: supplychain.DiffPackages(fromPkgs, toPkgs, envIntDefault(envCompareMaxPackages, defaultCompareMaxPackages))}
}

func (rt *Router) sbomPackages(ctx context.Context, app, attemptID string) ([]supplychain.Package, bool) {
	data, _, err := rt.supplyChain.OpenSBOM(ctx, app, attemptID)
	if err != nil {
		return nil, false
	}
	_, pkgs, err := supplychain.ParseSBOM(data)
	return pkgs, err == nil
}

func (rt *Router) compareImageSize(ctx context.Context, app string, from, to *store.DeployAttempt) *deployCompareImageSize {
	if rt.buildPerf == nil || from == nil || to == nil {
		return nil
	}
	runs, err := rt.buildPerf.ListBuildRuns(ctx, app, buildRunsForSize)
	if err != nil {
		return nil
	}
	size := func(image string) int64 {
		for _, r := range runs {
			if r.Tag == image && r.ImageBytes > 0 {
				return r.ImageBytes
			}
		}
		return 0
	}
	f, t := size(from.Image), size(to.Image)
	if f == 0 || t == 0 {
		return &deployCompareImageSize{FromBytes: f, ToBytes: t, Note: "The size of one side was not recorded, for example an image pulled from a registry."}
	}
	return &deployCompareImageSize{FromBytes: f, ToBytes: t, DeltaBytes: t - f}
}

// migrationWarnings flags what can change data: a pre-deploy command and commits that mention a migration.
// It reads commit messages only, so it is a hint and never proof that no migration exists.
func (rt *Router) migrationWarnings(ctx context.Context, app string, commits []repolayout.Commit) []string {
	out := []string{}
	if svc, err := rt.apps.GetDesiredService(ctx, app); err == nil && svc.Hooks != nil && svc.Hooks.PreDeploy != "" {
		out = append(out, "A pre-deploy command runs before this release starts. A rollback does not undo what it changed.")
	}
	n := 0
	for _, c := range commits {
		if strings.Contains(strings.ToLower(c.Message), "migrat") {
			n++
		}
	}
	if n > 0 {
		out = append(out, fmt.Sprintf("%d commit message(s) in this range mention a migration.", n))
	}
	return out
}

// attemptByID returns the attempt of app, or nil when it is unknown.
func (rt *Router) attemptByID(ctx context.Context, app, id string) *store.DeployAttempt {
	if id == "" {
		return nil
	}
	a, err := rt.deployAttempts.GetDeployAttempt(ctx, id)
	if err != nil || a.ServiceName != app {
		return nil
	}
	return a
}

const summaryEnvKeys = 5

// changeSummaryFor is the short "what changed" text for a finished deploy against the
// previous succeeded one. It names env keys only, never values, and is empty when
// there is no earlier deploy or nothing worth saying.
func (rt *Router) changeSummaryFor(ctx context.Context, app, id string) string {
	cur := rt.attemptByID(ctx, app, id)
	if cur == nil || rt.deployAttempts == nil {
		return ""
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return ""
	}
	var prev *store.DeployAttempt
	for i := range attempts {
		a := &attempts[i]
		if a.ID != id && a.Status == store.DeployAttemptStatusSucceeded && a.StartedAt.Before(cur.StartedAt) && (prev == nil || a.StartedAt.After(prev.StartedAt)) {
			prev = a
		}
	}
	if prev == nil {
		return ""
	}
	var lines []string
	if prev.CommitSHA != "" && cur.CommitSHA != "" && prev.CommitSHA != cur.CommitSHA {
		lines = append(lines, "Commit "+shortSHA(prev.CommitSHA)+" to "+shortSHA(cur.CommitSHA))
	}
	if p := rt.comparePackages(ctx, app, prev, cur); p.State == comparePackagesOK && len(p.Added)+len(p.Removed)+len(p.Changed) > 0 {
		lines = append(lines, fmt.Sprintf("Packages: %d added, %d removed, %d changed", len(p.Added), len(p.Removed), len(p.Changed)))
	}
	if s := rt.compareImageSize(ctx, app, prev, cur); s != nil && s.DeltaBytes != 0 {
		lines = append(lines, fmt.Sprintf("Image size: %+.1f MB", float64(s.DeltaBytes)/(1<<20)))
	}
	var keys []string
	for _, c := range diffDeployCompareEnv(prev.Snapshot.Env, cur.Snapshot.Env) {
		keys = append(keys, c.Key+" "+c.Status)
	}
	if len(keys) > 0 {
		extra := ""
		if len(keys) > summaryEnvKeys {
			extra, keys = fmt.Sprintf(" and %d more", len(keys)-summaryEnvKeys), keys[:summaryEnvKeys]
		}
		lines = append(lines, "Env keys: "+strings.Join(keys, ", ")+extra)
	}
	if len(lines) == 0 {
		return ""
	}
	return "**What changed since the last deploy**\n\n- " + strings.Join(lines, "\n- ")
}

func joinReleaseNotes(notes, summary string) string {
	switch {
	case summary == "":
		return notes
	case notes == "":
		return summary
	}
	return summary + "\n\n" + notes
}

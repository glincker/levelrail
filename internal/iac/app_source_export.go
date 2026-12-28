package iac

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// appSource writes a connected repository into the export and turns build from
// the image it last produced into the build that produces it. A source an App
// document cannot describe keeps the image and gets a warning.
func (e *exporter) appSource(ctx context.Context, l loader, app string, build *outBuild) (*sourceFields, error) {
	// ref: 4436404ac3e2
	if err := l.gitSourceOf(ctx, app); err != nil {
		return nil, err
	}
	if err, denied := e.st.denied[gitSourceKey(app)]; denied && !IsUnavailable(err) {
		e.warns = append(e.warns, fmt.Sprintf("app %s: its repository could not be read, so the export runs the image it has now", app))
		return nil, nil
	}
	g := e.st.apps[app].source
	if g == nil {
		return nil, nil
	}
	if what := g.fanOut(); what != "" {
		e.warns = append(e.warns, fmt.Sprintf("app %s is built from a repository with %s, which is not exported; the export runs the image it has now", app, what))
		return nil, nil
	}
	src, b := sourceFromWire(g)
	if _, had := withoutUserinfo(g.RepoURL); had {
		e.warns = append(e.warns, fmt.Sprintf("app %s: the login inside its repository address was left out", app))
	}
	if g.StaticSPA {
		e.warns = append(e.warns, fmt.Sprintf("app %s: the single page app fallback is not exported and is kept when the export is applied", app))
	}
	if e.opts.Portable && src.Connection != "" {
		e.warns = append(e.warns, fmt.Sprintf("app %s: its git connection was left out; connect the account on the other install", app))
		src.Connection = ""
	}
	src.Previews, src.WaitForCI = onlyTrue(src.Previews), onlyTrue(src.WaitForCI)
	src.DependencyFilter, src.Submodules, src.LFS = onlyTrue(src.DependencyFilter), onlyTrue(src.Submodules), onlyTrue(src.LFS)
	if *src.ReportStatus {
		src.ReportStatus = nil
	}
	src.Branches, src.Tags, src.RequiredChecks = nonEmptyList(src.Branches), nonEmptyList(src.Tags), nonEmptyList(src.RequiredChecks)
	if src.Trigger == spec.TriggerModePush {
		src.Trigger = ""
	}
	*build = outBuild{Type: b.Type, Path: b.Path, BaseDirectory: b.BaseDirectory, Command: b.Command, Publish: b.Publish,
		WatchPaths: *b.WatchPaths, WatchPathsIgnore: *b.WatchPathsIgnore, Args: b.Args, Secrets: b.Secrets}
	return &src, nil
}

// onlyTrue leaves out a switch at its default, off.
func onlyTrue(v *bool) *bool {
	if v == nil || !*v {
		return nil
	}
	return v
}

func nonEmptyList(v *[]string) *[]string {
	if v == nil || len(*v) == 0 {
		return nil
	}
	return v
}

// appSnapshot writes the pre-deploy snapshot policy when one is on.
func (e *exporter) appSnapshot(ctx context.Context, l loader, app string) (*snapshotFields, error) {
	if err := l.snapshotOf(ctx, app); err != nil {
		return nil, err
	}
	cur := e.st.apps[app].snapshot
	if cur == nil || cur.Mode == "" || cur.Mode == store.PredeployModeOff {
		return nil, nil
	}
	out := &snapshotFields{Mode: cur.Mode}
	if cur.TargetID == "" {
		return out, nil
	}
	if _, known := e.st.backupTargetNames[cur.TargetID]; !known {
		var all []wireBackupTarget
		if err := l.fetch(ctx, "backup-targets", "list backup targets", "/api/v1/backup-targets", &all); err != nil {
			return nil, err
		}
		for _, t := range all {
			e.st.backupTargetNames[t.ID] = t.Name
		}
	}
	if out.Target = e.st.backupTargetNames[cur.TargetID]; out.Target == "" {
		e.warns = append(e.warns, fmt.Sprintf("app %s: the backup target of its pre-deploy snapshot could not be read and was left out", app))
	}
	return out, nil
}

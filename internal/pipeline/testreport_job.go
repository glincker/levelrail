package pipeline

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type testReportStore interface {
	SavePipelineTestReport(ctx context.Context, r store.PipelineTestReport) error
}

type testHistoryStore interface {
	RecordPipelineTestResults(ctx context.Context, pipelineID, runID, jobKey string, cases []store.PipelineTestCase, lim store.PipelineTestHistoryLimits, now time.Time) error
}

// reportTarOverhead is the tar header and padding allowance per report file.
const reportTarOverhead = 4096

// collectTestReports reads a job's declared reports out of its container, whatever
// the job's result. It never changes that result: problems become warnings.
func (jr *jobRun) collectTestReports(ctx context.Context) {
	// ref: ff7211281aa8
	st, ok := jr.e.cfg.Store.(testReportStore)
	jr.mu.Lock()
	cid := jr.containerID
	jr.mu.Unlock()
	if !ok || len(jr.jd.Reports) == 0 || cid == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, jr.e.finallyTimeout(0))
	defer cancel()
	lim := DefaultTestReportLimits
	if f := jr.e.cfg.TestReportLimits; f != nil {
		lim = f(ctx)
	}
	rep := store.PipelineTestReport{RunID: jr.run.ID, JobKey: jr.row.Key, CreatedAt: jr.e.cfg.Now()}
	b := &reportBuilder{rep: &rep, lim: lim, mask: jr.mask.mask, withhold: !jr.maskAllSecrets(ctx)}
	if b.withhold {
		b.warn("reports", "failure text withheld because the job's secrets could not be resolved for redaction")
	}
	// Untrusted code writes its own reports, so it must not shape or evict the trusted history.
	history, canRecord := jr.e.cfg.Store.(testHistoryStore)
	b.history = canRecord && !b.withhold && lim.History.MaxCases > 0 && jr.run.Isolation == ""
	left := lim.MaxBytes
	seen := map[string]bool{}
	for _, spec := range jr.jd.Reports {
		files, warned := rep.Files, len(rep.Warnings)
		if err := jr.readReport(ctx, cid, spec, b, &left, seen); err != nil {
			b.warn(spec.Path, err.Error())
		}
		if spec.Type == ReportJUnit && (rep.Files == files || len(rep.Warnings) != warned) {
			b.unreliable = true
		}
	}
	if rep.Files == 0 && len(rep.Warnings) == 0 {
		b.warn("reports", "no report files matched")
	}
	jr.judgeMutes(ctx, b)
	if err := st.SavePipelineTestReport(context.WithoutCancel(ctx), rep); err != nil {
		jr.e.cfg.Logger.Warn("pipeline: store test report failed", slog.String("run_id", jr.run.ID), slog.String("job_id", jr.row.ID), slog.String("error", err.Error()))
		return
	}
	if b.history {
		if err := history.RecordPipelineTestResults(context.WithoutCancel(ctx), jr.run.PipelineID, jr.run.ID, testHistoryKey(jr.jd, jr.row.Key, jr.row.MatrixJSON), b.cases, lim.History, rep.CreatedAt); err != nil {
			jr.e.cfg.Logger.Warn("pipeline: record test history failed", slog.String("run_id", jr.run.ID), slog.String("job_id", jr.row.ID), slog.String("error", err.Error()))
		}
	}
	jr.logJob(fmt.Sprintf("test report: %d tests, %d failed, %d errors, %d skipped from %d files", rep.Total, rep.Failed, rep.Errored, rep.Skipped, rep.Files))
	if rep.Coverage != nil {
		jr.logJob(fmt.Sprintf("coverage: %.1f%% of %d lines (%s)", rep.Coverage.Percent, rep.Coverage.LinesTotal, rep.Coverage.Format))
	}
}

// maskAllSecrets registers every secret the job references, including those of
// steps that ran before a restart or approval gate.
func (jr *jobRun) maskAllSecrets(ctx context.Context) bool {
	if jr.run.Isolation != "" {
		return true
	}
	all := true
	for _, p := range jr.plan {
		step := jr.stepAt(p)
		if _, err := jr.stepScope(ctx, step, step.Run); err != nil {
			all = false
		}
	}
	return all
}

// openWorkspaceDir copies dir out of the container after checking that no part of
// it is a symlink, which the archive API would otherwise follow out of the workspace.
func (jr *jobRun) openWorkspaceDir(ctx context.Context, cid, target string, streamCap int64) (io.ReadCloser, docker.PathStat, error) {
	var parts []string
	for p := target; p != "." && p != ""; p = path.Dir(p) {
		parts = append([]string{p}, parts...)
	}
	for _, p := range parts {
		rc, stat, err := jr.rt.CopyFromContainer(ctx, cid, path.Join(workspaceDir, p), streamCap)
		if err != nil {
			return nil, docker.PathStat{}, err
		}
		if stat.Mode&os.ModeSymlink != 0 || stat.LinkTarget != "" {
			_ = rc.Close()
			return nil, docker.PathStat{}, errors.New("symlinks are not followed")
		}
		if p == target {
			return rc, stat, nil
		}
		_ = rc.Close()
	}
	return nil, docker.PathStat{}, errors.New("empty report path")
}

func (jr *jobRun) readReport(ctx context.Context, cid string, spec ReportSpec, b *reportBuilder, left *int64, seen map[string]bool) error {
	dir, pattern, err := splitReportPath(spec.Path)
	if err != nil {
		return err
	}
	target := path.Join(dir, pattern)
	wild := hasWildcard(pattern)
	if wild {
		target = dir
	}
	streamCap := 2*b.lim.MaxBytes + int64(b.lim.MaxFiles+1)*reportTarOverhead
	rc, _, err := jr.openWorkspaceDir(ctx, cid, target, streamCap)
	if err != nil {
		return reportReadError(err)
	}
	defer func() { _ = rc.Close() }()
	tr := tar.NewReader(rc)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return reportReadError(err)
		}
		// Entry names are rooted at the copied item: "dir/file" or "file".
		name := path.Clean(h.Name)
		file := target
		if wild {
			if path.Dir(name) != path.Base(dir) {
				continue
			}
			if m, _ := path.Match(pattern, path.Base(name)); !m {
				continue
			}
			file = path.Join(dir, path.Base(name))
		} else if name != pattern {
			continue
		}
		if seen[file] {
			continue
		}
		seen[file] = true
		if h.Typeflag != tar.TypeReg {
			b.warn(file, "skipped, not a regular file")
			continue
		}
		if b.rep.Files >= b.lim.MaxFiles || h.Size > *left || h.Size < 0 {
			b.rep.Truncated = true
			b.warn(file, "skipped, over the report file or size limit")
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, h.Size))
		if err != nil {
			return reportReadError(err)
		}
		*left -= int64(len(data))
		b.rep.Files++
		// Both clocks have whole seconds, so an equal time may still predate the step.
		if spec.Type == ReportJUnit && h.ModTime.Unix() <= jr.mute.since {
			b.unreliable = true
		}
		parse := b.parseJUnit
		if spec.Type == ReportCoverage {
			parse = b.parseCoverage
		}
		if err := parse(data); err != nil {
			b.warn(file, err.Error())
		}
	}
}

func reportReadError(err error) error {
	switch {
	case errors.Is(err, docker.ErrArchivePathNotFound):
		return errors.New("path not found")
	case errors.Is(err, docker.ErrArchiveTooLarge):
		return errors.New("larger than the report size limit")
	}
	return fmt.Errorf("could not be read: %w", err)
}

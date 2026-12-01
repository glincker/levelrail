package secretscan

import (
	"bufio"
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"
)

// SourceGitHistory marks a finding in a line a recent commit added, even if a later commit removed it.
const SourceGitHistory = "git_history"

// History scan states; shallow means unknown, never clean.
const (
	HistoryOff     = "off"
	HistoryShallow = "shallow"
	HistoryScanned = "scanned"
)

// ScanGitHistory checks lines added by the last depth commits. depth <= 0 is off.
// A shallow clone reports HistoryShallow instead of a clean result.
func ScanGitHistory(ctx context.Context, dir string, depth int, lim Limits) (Result, string, error) {
	var res Result
	if depth <= 0 {
		return res, HistoryOff, nil
	}
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--is-shallow-repository").Output() //nolint:gosec // fixed argv, no shell
	if err != nil {
		return res, "", err
	}
	if strings.TrimSpace(string(out)) == "true" {
		return res, HistoryShallow, nil
	}
	patch, err := exec.CommandContext(ctx, "git", "-C", dir, "log", "-p", "--no-color", "-n", strconv.Itoa(depth), "--format=commit %H").Output() //nolint:gosec // fixed argv, no shell
	if err != nil {
		return res, "", err
	}
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(patch))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	commit := ""
	for sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, "commit "); ok {
			commit = rest
			continue
		}
		if !strings.HasPrefix(line, "+") || strings.HasPrefix(line, "+++") {
			continue
		}
		for _, m := range matchRules(line[1:]) {
			key := commit + m.rule + Fingerprint(m.rule, m.value)
			if seen[key] {
				continue
			}
			if len(res.Findings) >= lim.MaxFindings {
				res.Truncated = true
				return res, HistoryScanned, nil
			}
			seen[key] = true
			res.Findings = append(res.Findings, Finding{RuleID: m.rule, Source: SourceGitHistory, Path: commit, Fingerprint: Fingerprint(m.rule, m.value)})
		}
	}
	return res, HistoryScanned, sc.Err()
}

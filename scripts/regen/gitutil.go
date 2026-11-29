package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

func gitLines(ctx context.Context, root string, args ...string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // fixed git verbs from this tool
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	var lines []string
	for _, l := range strings.Split(string(out), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

func repoRoot(ctx context.Context, dir string) (string, error) {
	l, err := gitLines(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil || len(l) == 0 {
		return "", fmt.Errorf("not inside a git repository: %w", err)
	}
	return l[0], nil
}

// repoFiles lists tracked plus untracked-not-ignored files, sorted.
func repoFiles(ctx context.Context, root string) ([]string, error) {
	l, err := gitLines(ctx, root, "ls-files", "-co", "--exclude-standard")
	sort.Strings(l)
	return l, err
}

func trackedFiles(ctx context.Context, root string) ([]string, error) {
	l, err := gitLines(ctx, root, "ls-files")
	sort.Strings(l)
	return l, err
}

// changedSince is the union of committed, staged, unstaged and untracked paths since the merge base.
func changedSince(ctx context.Context, root, base string) ([]string, error) {
	mb, err := gitLines(ctx, root, "merge-base", base, "HEAD")
	if err != nil || len(mb) == 0 {
		return nil, fmt.Errorf("cannot find merge base with %s (fetch it or pass --base): %w", base, err)
	}
	diff, err := gitLines(ctx, root, "diff", "--name-only", mb[0])
	if err != nil {
		return nil, err
	}
	untracked, err := gitLines(ctx, root, "ls-files", "-o", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	return uniqSorted(append(diff, untracked...)), nil
}

func stagedPaths(ctx context.Context, root string) ([]string, error) {
	l, err := gitLines(ctx, root, "diff", "--cached", "--name-only")
	return uniqSorted(l), err
}

func uniqSorted(in []string) []string {
	sort.Strings(in)
	out := in[:0]
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}

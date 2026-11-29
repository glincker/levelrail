package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
)

// resolveConflicts fixes conflicted generated outputs during a rebase or merge.
// It takes our side to drop the markers, regenerates from the merged inputs and
// stages only those paths. Anything else conflicted is listed and never touched.
func resolveConflicts(ctx context.Context, root string, m *Manifest, set Settings, out io.Writer) int {
	conflicted, err := gitLines(ctx, root, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		_, _ = fmt.Fprintln(out, "regen:", err)
		return 2
	}
	if len(conflicted) == 0 {
		_, _ = fmt.Fprintln(out, "regen: no conflicted paths")
		return 0
	}
	owners := map[string][]string{} // conflicted generated path -> generator ids
	var rest []string
	for _, p := range conflicted {
		for _, e := range m.Entries {
			if e.Kind == kindGenerator && newGlobSet(e.Outputs).match(p) {
				owners[p] = append(owners[p], e.ID)
			}
		}
		if len(owners[p]) == 0 {
			rest = append(rest, p)
		}
	}
	if len(owners) == 0 {
		_, _ = fmt.Fprintf(out, "regen: no conflicted generated output; left alone: %s\n", strings.Join(rest, ", "))
		return 1
	}

	idSet := map[string]bool{}
	for _, ids := range owners {
		for _, id := range ids {
			idSet[id] = true
		}
	}
	// Regenerating from a half merged input would bake the conflict into the output.
	var blocked []string
	for id := range idSet {
		for _, p := range newGlobSet(m.byID(id).Inputs).filter(rest) {
			blocked = append(blocked, fmt.Sprintf("%s (input of %s)", p, id))
		}
	}
	if len(blocked) > 0 {
		blocked = uniqSorted(blocked)
		_, _ = fmt.Fprintf(out, "regen: refusing, resolve these generator inputs first: %s\n", strings.Join(blocked, ", "))
		return 1
	}

	var paths, ids []string
	for p, o := range owners {
		paths = append(paths, p)
		ids = append(ids, o...)
	}
	paths, ids = uniqSorted(paths), uniqSorted(ids)
	var taken []string
	left := map[string]string{}
	for _, p := range paths {
		if _, err := gitLines(ctx, root, "checkout", "--ours", "--", p); err != nil {
			left[p] = "no usable side to take: " + firstLines(err.Error(), 1)
			continue
		}
		taken = append(taken, p)
	}

	files, err := repoFiles(ctx, root)
	if err != nil {
		_, _ = fmt.Fprintln(out, "regen:", err)
		return 2
	}
	order, err := topoOrder(ids, m.graph(files))
	if err != nil {
		_, _ = fmt.Fprintln(out, "regen:", err)
		return 2
	}
	binDir, err := os.MkdirTemp("", "regen-bin-")
	if err != nil {
		_, _ = fmt.Fprintln(out, "regen:", err)
		return 2
	}
	defer func() { _ = os.RemoveAll(binDir) }()
	r := &Runner{root: root, m: m, files: files, set: set, binDir: binDir, out: out}
	status := map[string]Result{}
	for _, res := range r.runAll(ctx, order, true) {
		status[res.ID] = res
	}

	for _, p := range taken {
		bad := ""
		for _, id := range owners[p] {
			switch res := status[id]; res.Status {
			case stOK, stCached, stFixed:
			default:
				bad = fmt.Sprintf("%s %s %s", id, res.Status, res.Detail)
			}
		}
		if bad == "" {
			if _, err := gitLines(ctx, root, "add", "--", p); err != nil {
				left[p] = err.Error()
				continue
			}
			_, _ = fmt.Fprintf(out, "resolved: %s (%s)\n", p, strings.Join(owners[p], ", "))
			continue
		}
		// Fail open: put the markers back so the file looks as git left it.
		_, _ = gitLines(ctx, root, "checkout", "-m", "--", p)
		left[p] = strings.TrimSpace(bad)
	}
	for _, p := range paths {
		if why, ok := left[p]; ok {
			_, _ = fmt.Fprintf(out, "left conflicted: %s: %s\n", p, why)
		}
	}
	if len(rest) > 0 {
		_, _ = fmt.Fprintf(out, "left alone (not a generated output): %s\n", strings.Join(rest, ", "))
	}
	if len(left) > 0 || len(rest) > 0 {
		return 1
	}
	return 0
}

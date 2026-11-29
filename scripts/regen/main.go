// Command regen is the single entry point for every generated file: it reads
// scripts/regen/manifest.yaml, selects generators from a diff, checks them
// without writing tracked files, and regenerates only what is stale.
//
// Usage (repo root): go run ./scripts/regen [--plan|--check|--fix] [--all|--changed|--staged|--only a,b]
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const manifestRel = "scripts/regen/manifest.yaml"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	set := loadSettings()
	fs := flag.NewFlagSet("regen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	plan := fs.Bool("plan", false, "print the generators the selection triggers, run nothing")
	check := fs.Bool("check", false, "report stale files with their fix command, write nothing tracked (default)")
	fix := fs.Bool("fix", false, "regenerate only the stale generators")
	all := fs.Bool("all", false, "select every generator")
	changed := fs.Bool("changed", false, "select by diff against the merge base (default)")
	staged := fs.Bool("staged", false, "select by the staged paths only")
	base := fs.String("base", set.Base, "ref whose merge base with HEAD anchors --changed (env REGEN_BASE)")
	only := fs.String("only", "", "comma separated generator ids")
	timings := fs.Bool("timings", false, "print per-generator durations, slowest first")
	paths := fs.String("paths", "", "comma separated paths to treat as changed, for --plan")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	_ = check
	ctx := context.Background()
	if set.BudgetSeconds > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(set.BudgetSeconds)*time.Second)
		defer cancel()
	}
	wd, _ := os.Getwd()
	root, err := repoRoot(ctx, wd)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "regen:", err)
		return 2
	}
	m, err := loadManifest(filepath.Join(root, manifestRel))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "regen:", err)
		return 2
	}
	files, err := repoFiles(ctx, root)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "regen:", err)
		return 2
	}

	var ids []string
	var sel Selection
	switch {
	case *only != "":
		for _, id := range strings.Split(*only, ",") {
			if e := m.byID(id); e == nil {
				_, _ = fmt.Fprintf(stderr, "regen: unknown generator %q\n", id)
				return 2
			}
			ids = append(ids, id)
		}
	case *all:
		for _, e := range m.Entries {
			if e.Kind == kindGenerator || e.Kind == kindCheck {
				ids = append(ids, e.ID)
			}
		}
	default:
		var paths2 []string
		switch {
		case *paths != "":
			paths2 = strings.Split(*paths, ",")
		case *staged:
			paths2, err = stagedPaths(ctx, root)
		default:
			_ = changed
			paths2, err = changedSince(ctx, root, *base)
		}
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "regen:", err)
			return 2
		}
		sel, err = m.selectFor(paths2, files)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "regen:", err)
			return 2
		}
		ids = sel.IDs
	}
	order, err := topoOrder(ids, m.graph(files))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "regen:", err)
		return 2
	}
	ids = order

	if *plan {
		printPlan(stdout, m, ids, sel)
		return 0
	}
	if len(ids) == 0 {
		_, _ = fmt.Fprintln(stdout, "regen: nothing to do, no generator input matched")
		return 0
	}
	binDir, err := os.MkdirTemp("", "regen-bin-")
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "regen:", err)
		return 2
	}
	defer func() { _ = os.RemoveAll(binDir) }()
	r := &Runner{root: root, m: m, files: files, set: set, binDir: binDir, out: stdout}
	start := time.Now()
	results := r.runAll(ctx, ids, *fix)
	if *timings {
		printTimings(stdout, results, r.buildTime())
	}
	return report(stdout, m, results, r.buildTime(), time.Since(start))
}

func printPlan(w io.Writer, m *Manifest, ids []string, sel Selection) {
	_, _ = fmt.Fprintf(w, "regen plan: %d generator(s)\n", len(ids))
	for _, id := range ids {
		e := m.byID(id)
		why := sel.Reasons[id]
		if why == "" {
			why = "selected"
		}
		_, _ = fmt.Fprintf(w, "  %-24s %s\n    fix: %s\n", id, why, e.fixCommand())
	}
	if len(sel.Manual) > 0 {
		_, _ = fmt.Fprintf(w, "review by hand (not regenerated): %s\n", strings.Join(sel.Manual, ", "))
	}
}

func printTimings(w io.Writer, results []Result, built time.Duration) {
	byDur := append([]Result(nil), results...)
	sort.Slice(byDur, func(i, j int) bool { return byDur[i].Dur > byDur[j].Dur })
	_, _ = fmt.Fprintf(w, "timings: generator build %.2fs (only generators that missed the cache)\n", built.Seconds())
	for _, res := range byDur {
		_, _ = fmt.Fprintf(w, "  %7.2fs  %-24s %s\n", res.Dur.Seconds(), res.ID, res.Status)
	}
}

func report(w io.Writer, m *Manifest, results []Result, built, total time.Duration) int {
	sort.Slice(results, func(i, j int) bool { return results[i].ID < results[j].ID })
	bad := 0
	counts := map[string]int{}
	for _, res := range results {
		counts[res.Status]++
		e := m.byID(res.ID)
		_, _ = fmt.Fprintf(w, "%-11s %-24s %6.1fs %s\n", res.Status, res.ID, res.Dur.Seconds(), res.Detail)
		switch res.Status {
		case stStale:
			bad++
			for _, f := range res.Stale {
				_, _ = fmt.Fprintf(w, "stale: %s (%s) fix: %s\n", f, res.ID, e.fixCommand())
			}
			if res.Detail != "" {
				_, _ = fmt.Fprintf(w, "  generator said: %s\n", res.Detail)
			}
		case stFailed:
			bad++
		}
	}
	_, _ = fmt.Fprintf(w, "regen: %d ok, %d cached, %d fixed, %d stale, %d failed, %d unverified (build %.1fs lazily, total %.1fs)\n",
		counts[stOK], counts[stCached], counts[stFixed], counts[stStale], counts[stFailed], counts[stUnverified], built.Seconds(), total.Seconds())
	if bad > 0 {
		return 1
	}
	return 0
}

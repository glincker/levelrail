package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func buildsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s builds list [--app A] [--status S] [--limit N]
  %[1]s builds show <id>
  %[1]s builds logs <id> [-f] [--stage NAME]
  %[1]s builds logdiff <id> [--against ID] [--json]
  %[1]s builds record <id>
  %[1]s builds cancel <id>
  %[1]s builds retry <id>
  %[1]s builds cache [--node N]
  %[1]s builds cache quota [--app-quota-gb N] [--reclaim APP]
  %[1]s builds prune [--node N] [--older-than-hours H] [--apply]
  %[1]s builds queue [--json]
  %[1]s builds runners [--json]
  %[1]s builds runners elastic preview [-o json]
  %[1]s builds guardrails [show] [--json]
  %[1]s builds guardrails --fix [--yes] [--json]
  %[1]s builds drivers [--json]
  %[1]s builds drivers set <buildkit|buildah|ko>
  %[1]s builds placement show [-o json]
  %[1]s builds placement set [--order ID1,ID2] [--default ID] [--control-plane last_resort|never|allow] [-o json]
  %[1]s builds runner <app> [--mode auto|control_plane|node] [--node N] [--pin] [--label K=V]
  %[1]s builds pause [--reason TEXT]
  %[1]s builds drain [--reason TEXT]
  %[1]s builds resume
  %[1]s builds kill-all --yes [--reason TEXT] [--pause]

The build center: queued, running and finished builds across every app with
duration, cache hit ratio, image size change and the node that ran each one.
logs prints a build's log with a stage prefix when stages were recorded (-f follows live,
--stage shows one stage) and exits 5 when the build failed. retry rebuilds the connected branch of a failed or canceled build. prune
previews by default and only removes idle BuildKit cache with --apply; cache
an in-flight build holds is never removed. cache quota shows the per app quota
(0 is off) and the recent reclaims; --app-quota-gb changes the live setting
(root or admin), --reclaim trims one app now. pause and drain hold new builds
in the queue (running builds finish), resume starts them again, and kill-all
cancels every queued and running build after a password step-up. guardrails shows
what each build server can take and whether the limits are safe, custom or
danger. runner shows
or sets where an app builds: control_plane never sends its builds to a node,
node needs --node (--pin refuses any other runner), auto lets the router choose.
`, prog)
}

// runBuilds implements "builds": the build queue, history and build cache.
func runBuilds(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, buildsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, buildsUsage(prog))
		return exitOK
	case "list":
		return runBuildsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "show":
		return runBuildsShow(prog, args[1:], stdout, stderr, lookupEnv)
	case "logs":
		return runBuildsLogs(prog, args[1:], stdout, stderr, lookupEnv)
	case "logdiff":
		return runBuildsLogDiff(prog, args[1:], stdout, stderr, lookupEnv)
	case "record":
		return runBuildsRecord(prog, args[1:], stdout, stderr, lookupEnv)
	case "cancel":
		return runBuildsAction(prog, "cancel", args[1:], stdout, stderr, lookupEnv)
	case "retry":
		return runBuildsAction(prog, "retry", args[1:], stdout, stderr, lookupEnv)
	case "cache":
		return runBuildsCache(prog, args[1:], stdout, stderr, lookupEnv)
	case "prune":
		return runBuildsPrune(prog, args[1:], stdout, stderr, lookupEnv)
	case "queue":
		return runBuildsQueue(prog, args[1:], stdout, stderr, lookupEnv)
	case "runners":
		return runBuildsRunnersGroup(prog, args[1:], stdout, stderr, lookupEnv)
	case "guardrails":
		return runBuildsGuardrails(prog, args[1:], stdout, stderr, lookupEnv)
	case "drivers":
		return runBuildsDrivers(prog, args[1:], stdout, stderr, lookupEnv)
	case "placement":
		return runBuildsPlacement(prog, args[1:], stdout, stderr, lookupEnv)
	case "runner":
		return runBuildsRunner(prog, args[1:], stdout, stderr, lookupEnv)
	case "pause", "resume", "drain":
		return runBuildsQueueChange(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	case "kill-all":
		return runBuildsKillAll(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown builds subcommand %q\n\n%s", prog, args[0], buildsUsage(prog))
	return exitUsage
}

type buildsCall struct {
	client *Client
	jsonO  bool
	of     outputFlags
	rest   []string
}

func parseBuildsCall(prog, label string, args []string, stderr io.Writer, lookupEnv func(string) (string, bool), define func(*flag.FlagSet)) (buildsCall, int, bool) {
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	if define != nil {
		define(fs)
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, buildsUsage(prog)) }
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return buildsCall{}, code, false
	}
	return buildsCall{client: apiClientFromFlags(prog, apiURL, token, profile, lookupEnv), jsonO: jsonOut, of: of, rest: fs.Args()}, exitOK, true
}

func buildDuration(b apiclient.BuildResource) string {
	if b.DurationSeconds == nil {
		return "-"
	}
	return (time.Duration(*b.DurationSeconds * float64(time.Second))).Round(time.Second).String()
}

func buildCache(b apiclient.BuildResource) string {
	if b.CacheHitRatio == nil {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", *b.CacheHitRatio*100)
}

func buildDelta(b apiclient.BuildResource) string {
	if b.ImageBytes == 0 {
		return "-"
	}
	if b.ImageDeltaBytes == nil {
		return humanBytes(b.ImageBytes)
	}
	sign := "+"
	d := *b.ImageDeltaBytes
	if d < 0 {
		sign, d = "-", -d
	}
	out := fmt.Sprintf("%s (%s%s)", humanBytes(b.ImageBytes), sign, humanBytes(d))
	if bl := b.ImageBloat; bl != nil {
		out += fmt.Sprintf(" BLOAT +%.0f%%", bl.GrowthPercent)
		if bl.Layer != "" {
			out += " layer: " + bl.Layer
		}
	}
	return out
}

func buildNodeLabel(id string) string {
	if id == "" {
		return "local"
	}
	return id
}

func runBuildsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var app, status string
	var limit int
	c, code, ok := parseBuildsCall(prog, "builds list", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&app, "app", "", "only this app")
		fs.StringVar(&status, "status", "", "only this status: queued, running, succeeded, failed, canceled")
		fs.IntVar(&limit, "limit", 0, "most recent builds to load (default 100, max 500)")
	})
	if !ok {
		return code
	}
	res, err := c.client.ListBuilds(bg(), app, status, limit)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("list builds: %w", err))
	}
	return writeResult(stdout, stderr, c.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%d queued, %d running, %d finished (%d failed). Up to %d at once per node, target %s.\n",
			res.Counts.Queued, res.Counts.Running, res.Counts.Finished, res.Counts.Failed, res.Limit, res.Platforms.Host)
		tw := tabwriter.NewWriter(stdout, 0, 8, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tAPP\tSTATUS\tDURATION\tCACHE\tIMAGE\tNODE\tPLATFORM")
		for _, b := range res.Rows {
			st := b.Status
			if b.QueuePosition > 0 {
				st = fmt.Sprintf("queued #%d", b.QueuePosition)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", b.ID, b.App, st, buildDuration(b), buildCache(b), buildDelta(b), buildNodeLabel(b.Node), buildOrDash(b.Platform))
		}
		_ = tw.Flush()
	})
}

func buildOrDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func runBuildsShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseBuildsCall(prog, "builds show", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if len(c.rest) != 1 {
		return usageError(stderr, prog, "builds show takes one build ID")
	}
	b, err := c.client.GetBuild(bg(), c.rest[0])
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("show build: %w", err))
	}
	// Best effort: an older server or a build without stages just omits the driver.
	driver := ""
	if st, serr := c.client.GetDeployStages(bg(), b.App, b.ID); serr == nil {
		driver = st.Driver
	}
	return writeResult(stdout, stderr, c.of, b, func() {
		_, _ = fmt.Fprintf(stdout, "%s  %s  %s\n", b.ID, b.App, b.Status)
		if driver != "" {
			_, _ = fmt.Fprintf(stdout, "driver %s\n", driver)
		}
		_, _ = fmt.Fprintf(stdout, "duration %s, cache hit %s, image %s, node %s, platform %s\n", buildDuration(b), buildCache(b), buildDelta(b), buildNodeLabel(b.Node), buildOrDash(b.Platform))
		_, _ = fmt.Fprintf(stdout, "logs: %s apps deploys logs %s %s\n", prog, b.App, b.ID)
		if b.Error != "" {
			_, _ = fmt.Fprintf(stdout, "error: %s\n", b.Error)
		}
		if b.Hint != nil {
			_, _ = fmt.Fprintf(stdout, "hint: %s. %s %s\n", b.Hint.Title, b.Hint.Explanation, b.Hint.Suggestion)
		}
	})
}

func runBuildsAction(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var follow deployFollowFlags
	var define func(*flag.FlagSet)
	if verb == "retry" {
		define = follow.register
	}
	c, code, ok := parseBuildsCall(prog, "builds "+verb, args, stderr, lookupEnv, define)
	if !ok {
		return code
	}
	if len(c.rest) != 1 {
		return usageError(stderr, prog, "builds "+verb+" takes one build ID")
	}
	timeout, err := follow.window(lookupEnv)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, err)
	}
	id := c.rest[0]
	b, err := c.client.GetBuild(bg(), id)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds %s: %w", verb, err))
	}
	msg := ""
	if verb == "cancel" {
		err = c.client.CancelBuild(bg(), b.App, id)
	} else {
		var known map[string]bool
		if follow.wait {
			if known, err = deployAttemptIDs(bg(), c.client, b.App); err != nil {
				return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds %s: %w", verb, err))
			}
		}
		msg, err = c.client.RetryBuild(bg(), b.App, id)
		if err == nil && follow.wait {
			_, _ = fmt.Fprintf(stderr, "retry requested for build %s of %s %s\n", id, b.App, msg)
			next, werr := awaitNewAttempt(bg(), c.client, b.App, known, timeout)
			if werr != nil {
				return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds retry: %w", werr))
			}
			if next == "" {
				_, _ = fmt.Fprintf(stderr, "%s: no new deploy of %q appeared; it may be held, see \"%s apps deploys list %s\"\n", prog, b.App, prog, b.App)
				return exitDeployTimeout
			}
			return followDeploy(c.client, prog, b.App, next, timeout, c.of, stdout, stderr, c.jsonO)
		}
	}
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds %s: %w", verb, err))
	}
	res := map[string]string{"id": id, "app": b.App, "action": verb, "message": msg}
	return writeResult(stdout, stderr, c.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s requested for build %s of %s %s\n", verb, id, b.App, msg)
	})
}

func runBuildsCache(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "quota" {
		return runBuildsCacheQuota(prog, args[1:], stdout, stderr, lookupEnv)
	}
	var node string
	c, code, ok := parseBuildsCall(prog, "builds cache", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&node, "node", "", "node ID (default: the control plane's own node)")
	})
	if !ok {
		return code
	}
	res, err := c.client.GetBuildCache(bg(), node)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("build cache: %w", err))
	}
	return writeResult(stdout, stderr, c.of, res, func() {
		if !res.Supported {
			_, _ = fmt.Fprintf(stdout, "node %s does not report its build cache: %s\n", buildNodeLabel(node), res.Reason)
			return
		}
		_, _ = fmt.Fprintf(stdout, "%d records, %s total, %s in use, %s reclaimable\n", res.RecordCount, humanBytes(res.TotalBytes), humanBytes(res.InUseBytes), humanBytes(res.ReclaimableBytes))
		tw := tabwriter.NewWriter(stdout, 0, 8, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tTYPE\tSIZE\tUSES\tSTATE\tDESCRIPTION")
		for _, r := range res.Records {
			state := "idle"
			if r.InUse {
				state = "in use"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", shortImageID(r.ID), r.Type, humanBytes(r.SizeBytes), r.UsageCount, state, buildTruncate(strings.TrimSpace(r.Description), 60))
		}
		_ = tw.Flush()
	})
}

func buildTruncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "..."
}

func runBuildsPrune(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var node string
	hours := -1
	var apply bool
	c, code, ok := parseBuildsCall(prog, "builds prune", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&node, "node", "", "node ID (default: the control plane's own node)")
		fs.IntVar(&hours, "older-than-hours", -1, "only cache idle for at least this long (default 168)")
		fs.BoolVar(&apply, "apply", false, "remove the cache instead of only previewing")
	})
	if !ok {
		return code
	}
	req := apiclient.BuildCachePruneRequest{Node: node, Apply: apply}
	if hours >= 0 {
		req.OlderThanHours = &hours
	}
	res, err := c.client.PruneBuildCache(bg(), req)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("prune build cache: %w", err))
	}
	return writeResult(stdout, stderr, c.of, res, func() {
		if !res.Applied {
			_, _ = fmt.Fprintf(stdout, "%d records idle for %dh or more, %s would be freed. Run with --apply to remove them.\n", res.CandidateCount, res.OlderThanHours, humanBytes(res.WouldFreeBytes))
			return
		}
		_, _ = fmt.Fprintf(stdout, "removed %d records, freed %s\n", res.RemovedCount, humanBytes(res.FreedBytes))
	})
}

func runBuildsCacheQuota(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	quota := -1
	var reclaim string
	c, code, ok := parseBuildsCall(prog, "builds cache quota", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.IntVar(&quota, "app-quota-gb", -1, "set build.cache_app_quota_gb, the per app quota in GiB (0 turns it off)")
		fs.StringVar(&reclaim, "reclaim", "", "reclaim this app's cache down to its quota now")
	})
	if !ok {
		return code
	}
	if quota >= 0 {
		if _, err := c.client.PutRuntimeSetting(bg(), "build.cache_app_quota_gb", apiclient.RuntimeSettingWrite{Value: quota}); err != nil {
			return reportError(stdout, stderr, c.jsonO, fmt.Errorf("set build.cache_app_quota_gb: %w", err))
		}
	}
	if reclaim != "" {
		res, err := c.client.ReclaimAppBuildCache(bg(), reclaim)
		if err != nil {
			return reportError(stdout, stderr, c.jsonO, fmt.Errorf("reclaim build cache of %s: %w", reclaim, err))
		}
		return writeResult(stdout, stderr, c.of, res, func() {
			_, _ = fmt.Fprintf(stdout, "%s: removed %d records, freed %s, %d in use skipped\n", res.App, res.RemovedCount, humanBytes(res.FreedBytes), res.SkippedInUse)
		})
	}
	res, err := c.client.GetBuildCacheQuota(bg())
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("build cache quota: %w", err))
	}
	return writeResult(stdout, stderr, c.of, res, func() {
		appQuota := "off"
		if res.AppQuotaGB > 0 {
			appQuota = fmt.Sprintf("%d GiB", res.AppQuotaGB)
		}
		_, _ = fmt.Fprintf(stdout, "per app quota %s, up to %d records per reclaim\n", appQuota, res.ReclaimMaxRecords)
		if len(res.Reclaims) == 0 {
			_, _ = fmt.Fprintln(stdout, "no reclaims yet")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 8, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tTRIGGER\tWHEN\tFREED\tREMOVED\tIN USE\tNOTE")
		for _, r := range res.Reclaims {
			note := r.Skipped
			if r.Bounded {
				note = "record limit reached"
			}
			if r.Partial {
				note = "stopped early"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%d\t%s\n", r.App, r.Trigger, r.At.Local().Format(time.DateTime), humanBytes(r.FreedBytes), r.RemovedCount, r.SkippedInUse, buildOrDash(note))
		}
		_ = tw.Flush()
	})
}

func runBuildsRecord(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseBuildsCall(prog, "builds record", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if len(c.rest) != 1 {
		return usageError(stderr, prog, "builds record takes one build ID")
	}
	rec, err := c.client.GetBuildRecord(bg(), c.rest[0])
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("build record: %w", err))
	}
	return writeResult(stdout, stderr, c.of, rec, func() {
		_, _ = fmt.Fprintf(stdout, "%s  %s  key %s  signed %s\n%s\n", rec.BuildID, rec.App, rec.KeyID, rec.CreatedAt.Format(time.RFC3339), rec.Claims)
	})
}

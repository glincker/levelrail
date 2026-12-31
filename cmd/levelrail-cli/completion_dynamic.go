package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// The background refresh is the only place a server is called, so its wait is short and bounded.
	envCompleteTimeout     = "APP_COMPLETE_TIMEOUT"
	defaultCompleteTimeout = 2 * time.Second
	// Off switch for the background refresh only; cached answers keep working.
	envNoCompletionRefresh = "LEVELRAIL_NO_COMPLETION_REFRESH"

	kindApps      = "apps"
	kindProjects  = "projects"
	kindEnvs      = "environments"
	kindNodes     = "nodes"
	kindDomains   = "domains"
	kindDatabases = "databases"
	kindProfiles  = "profiles"
	// kindEnum is followed by the flag whose fixed values are offered.
	kindEnum = "enum:"
)

// Flags whose value is a server name worth completing.
var completeFlagKinds = map[string]string{
	"--profile": kindProfiles, "--project": kindProjects,
	"--env": kindEnvs, "--environment": kindEnvs, "--app": kindApps,
}

// Flags whose value comes from a fixed list, offered without asking the server.
var completeFlagEnums = map[string][]string{
	"--output":  {"json", "yaml", "table", "wide", "name"},
	"--status":  {"open", "resolved", "ignored", "succeeded", "failed", "running", "rolled_back", "pending", "fired", "canceled"},
	"--kind":    {"threshold", "crashloop", "cert_expiry", "node_offline", "mesh_link_down", "slo_burn", "backup_missing", "domain_health", "audit", "deploys", "pipelines"},
	"--context": {"production", "deploy-preview", "branch-deploy"},
}

// completeVerbKinds maps a verb path to the kind of name its first positional takes.
// It is built from one list so every verb and kind pair lives in a single place.
var completeVerbKinds = buildVerbKinds(map[string][]string{
	kindApps: {
		"deploy", "logs", "restart", "rollback",
		"apps get", "apps deploy", "apps wait", "apps restart", "apps restart-history", "apps stop", "apps start", "apps delete", "apps status",
		"apps logs", "apps rollback", "apps scale", "apps sleep", "apps diagnose", "apps metrics", "apps exec",
		"apps settings", "apps timeline", "apps revert", "apps summary",
		"env run", "apps scan exceptions list", "apps scan exceptions add", "apps scan exceptions remove",
	},
	kindNodes: {
		"nodes get", "nodes delete", "nodes cordon", "nodes uncordon", "nodes drain", "nodes undrain", "nodes workloads", "nodes set-labels",
		"nodes health", "nodes events", "nodes doctor", "nodes timeline", "nodes resources", "nodes labels", "nodes taint",
	},
	kindDomains: {
		"domains check", "domains diagnose", "domains doctor", "domains summary", "domains activity",
		"domains connectivity", "domains certificates", "domains cert", "domains rollback",
	},
	kindDatabases: {
		"databases get", "databases delete", "databases status", "databases stop", "databases start", "databases sleep", "databases wake",
		"databases logs", "databases metrics", "databases slow-queries", "databases growth", "databases schema-export", "databases restore-estimate", "databases backup-days", "databases report", "databases resource-recommendation",
		"databases query", "databases schema", "databases tunnel", "databases connection-string", "databases rotate-password",
		"databases set-project", "databases clear-project", "databases set-node", "databases clear-node",
	},
	kindEnvs: {
		"environments update", "environments delete", "environments set-default",
	},
})

func buildVerbKinds(byKind map[string][]string) map[string]string {
	out := map[string]string{}
	for kind, paths := range byKind {
		for _, p := range paths {
			out[p] = kind
		}
	}
	return out
}

// Flags that take a separate value, so that value is not mistaken for a positional.
var completeValueFlags = map[string]bool{
	"--profile": true, "--project": true, "--env": true, "--environment": true, "--app": true,
	"--api-url": true, "--token": true, "--output": true, "--query": true,
	"--status": true, "--kind": true, "--context": true,
}

// completionKindFor decides which server names fit the cursor position, or "" to let the static completion answer.
// words are everything typed after the program name; the last one is the partial word being completed.
func completionKindFor(words []string) (kind, cur string) {
	if len(words) == 0 {
		return "", ""
	}
	cur = words[len(words)-1]
	before := words[:len(words)-1]
	if len(before) > 0 {
		if _, ok := completeFlagEnums[before[len(before)-1]]; ok {
			return kindEnum + before[len(before)-1], cur
		}
		if k, ok := completeFlagKinds[before[len(before)-1]]; ok {
			return k, cur
		}
	}
	if strings.HasPrefix(cur, "-") {
		return "", cur
	}
	path := ""
	positionals := 0
	skipNext := false
	for _, w := range before {
		if skipNext {
			skipNext = false
			continue
		}
		if strings.HasPrefix(w, "-") {
			skipNext = completeValueFlags[w]
			continue
		}
		if positionals == 0 && isTreeChild(path, w) {
			path = strings.TrimSpace(path + " " + w)
			continue
		}
		positionals++
	}
	if k, ok := completeVerbKinds[path]; ok && positionals == 0 {
		return k, cur
	}
	return "", cur
}

func isTreeChild(path, name string) bool {
	for _, e := range walkCommandTree() {
		if e.path != path {
			continue
		}
		for _, c := range e.children {
			if c == name {
				return true
			}
		}
	}
	return false
}

// completeNames returns the sorted names of kind that start with cur.
func completeNames(kind, cur string, fetch func(kind string) []string) []string {
	var out []string
	for _, n := range fetch(kind) {
		if strings.HasPrefix(n, cur) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// refreshArg is the hidden sub-mode the background child runs in, so no new verb is registered.
const refreshArg = "__refresh"

// runHiddenComplete backs the shell scripts: it prints one candidate per line, nothing when the static completion should answer.
// It never prompts, never blocks on the network and never fails loudly, because a broken Tab press is worse than no suggestion.
func runHiddenComplete(prog string, args []string, stdout io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 2 && args[0] == refreshArg {
		refreshNames(prog, args[1], lookupEnv, time.Now())
		return exitOK
	}
	kind, cur := completionKindFor(args)
	if kind == "" {
		return exitOK
	}
	fetch := func(k string) []string {
		if flagName, ok := strings.CutPrefix(k, kindEnum); ok {
			return completeFlagEnums[flagName]
		}
		return cachedNames(prog, k, lookupEnv, time.Now())
	}
	for _, n := range completeNames(kind, cur, fetch) {
		_, _ = io.WriteString(stdout, n+"\n")
	}
	return exitOK
}

// spawnNamesRefresh starts the detached refresh child. It is a variable so tests assert the call without a process.
var spawnNamesRefresh = func(prog, kind string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, "__complete", refreshArg, kind) //nolint:gosec // re-runs this binary with fixed arguments
	cmd.Args[0] = prog
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

// cachedNames answers from the saved cache at once, stale or not, and asks for a background refresh when it is old.
func cachedNames(prog, kind string, lookupEnv func(string) (string, bool), now time.Time) []string {
	if kind == kindProfiles {
		return profileNames(prog)
	}
	profile := resolveProfile("", lookupEnv)
	key := suggestKey(prog, profile, lookupEnv)
	dir, err := configDir(prog)
	if err != nil {
		return nil
	}
	e := readSuggestNames(filepath.Join(dir, suggestNamesFile))[key][kind]
	ttl := durationEnv(lookupEnv, envSuggestNamesTTL, defaultSuggestNamesTTL)
	refreshable := !ciEnv(lookupEnv) && !envSet(lookupEnv, envNoCompletionRefresh)
	fresh := !e.At.IsZero() && now.Sub(e.At) <= ttl
	// Tried keeps a dead server from spawning a child on every Tab press.
	retryAfter := 2 * durationEnv(lookupEnv, envCompleteTimeout, defaultCompleteTimeout)
	if !fresh && refreshable && now.Sub(e.Tried) > retryAfter {
		markRefreshTried(prog, key, kind, now)
		spawnNamesRefresh(prog, kind)
	}
	return sanitizeNames(e.Names, lookupEnv)
}

// refreshNames is the child's work: one list call, then an atomic cache write. Failures leave the old cache alone.
func refreshNames(prog, kind string, lookupEnv func(string) (string, bool), now time.Time) {
	profile := resolveProfile("", lookupEnv)
	names := sanitizeNames(fetchNames(prog, profile, kind, lookupEnv), lookupEnv)
	recordSuggestNames(prog, suggestKey(prog, profile, lookupEnv), kind, names, now)
}

func profileNames(prog string) []string {
	ps, err := listProfiles(prog)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

func fetchNames(prog, profile, kind string, lookupEnv func(string) (string, bool)) []string {
	if !savedTokenMayBeSent(prog, "", "", lookupEnv) {
		return nil
	}
	token := resolveToken("", lookupEnv, prog, profile)
	if token == "" {
		return nil
	}
	client := NewClient(resolveAPIURL("", lookupEnv, prog, profile), token)
	ctx, cancel := context.WithTimeout(context.Background(), durationEnv(lookupEnv, envCompleteTimeout, defaultCompleteTimeout))
	defer cancel()
	var names []string
	switch kind {
	case kindApps:
		apps, err := client.ListApps(ctx)
		if err != nil {
			return nil
		}
		for _, a := range apps {
			names = append(names, a.Name)
		}
	case kindProjects:
		ps, err := client.ListProjects(ctx)
		if err != nil {
			return nil
		}
		for _, p := range ps {
			names = append(names, p.Name)
		}
	case kindDatabases:
		dbs, err := client.ListDatabases(ctx)
		if err != nil {
			return nil
		}
		for _, d := range dbs {
			names = append(names, d.Name)
		}
	case kindNodes:
		ns, err := client.ListNodes(ctx)
		if err != nil {
			return nil
		}
		for _, n := range ns {
			names = append(names, n.Name)
		}
	case kindDomains:
		ds, err := client.ListDomains(ctx)
		if err != nil {
			return nil
		}
		for _, d := range ds {
			names = append(names, d.Domain)
		}
	case kindEnvs:
		es, err := client.ListAllEnvironments(ctx)
		if err != nil {
			return nil
		}
		seen := map[string]bool{}
		for _, e := range es {
			if !seen[e.Name] {
				seen[e.Name] = true
				names = append(names, e.Name)
			}
		}
	}
	return names
}

package alerting

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

// LogScopeResource is the resource_id of a log rule that watches more than one
// app. Scope is honoured only there, so an app's own rules can never widen.
const LogScopeResource = "logscope:instance"

// Sources a scoped log rule can read, matching the log search's ?source=.
const (
	LogSourceApp    = "app"
	LogSourceNode   = "node"
	LogSourceHub    = "hub"
	LogSourceSyslog = "syslog"
)

// LogSelector narrows a scoped rule. An empty field does not narrow.
type LogSelector struct {
	Apps    []string `json:"apps,omitempty"`
	Project string   `json:"project,omitempty"`
	Tag     string   `json:"tag,omitempty"`
	// Servers are server names or ids; they narrow server logs and the apps placed there.
	Servers []string `json:"servers,omitempty"`
	// Devices are syslog sender addresses.
	Devices []string `json:"devices,omitempty"`
}

// Scoped reports whether the config names sources or a selector.
func (c LogRuleConfig) Scoped() bool { return len(c.Sources) > 0 || c.Selector != nil }

func (c LogRuleConfig) validateScope() error {
	// ref: 0d10fb09b050
	for _, s := range c.Sources {
		switch s {
		case LogSourceApp, LogSourceNode, LogSourceHub, LogSourceSyslog:
		default:
			return errors.New("sources must be app, node, hub or syslog")
		}
	}
	return nil
}

// ScopeSources returns the sources with the app default applied.
func (c LogRuleConfig) ScopeSources() []string {
	if len(c.Sources) == 0 {
		return []string{LogSourceApp}
	}
	return c.Sources
}

// LogTarget is one log stream a scoped rule reads.
type LogTarget struct {
	Source     string
	Label      string
	ResourceID string
}

// Name is how notices and samples refer to the target.
func (t LogTarget) Name() string {
	if t.Label == "" {
		return t.Source
	}
	return t.Source + " " + t.Label
}

// ScopedLogSource resolves a scope to log streams and reads them.
type ScopedLogSource interface {
	LogTargets(ctx context.Context, sources []string, sel LogSelector) (targets []LogTarget, skipped int, err error)
	ReadLogTarget(ctx context.Context, t LogTarget, from, to time.Time, query string, limit int) ([]telemetry.LogEntry, bool, error)
}

// LogScopeRead is one bounded read over every target of a scope. Entries are
// oldest first and carry their target's name in ResourceID.
type LogScopeRead struct {
	Targets   []LogTarget
	Entries   []telemetry.LogEntry
	Silent    []string
	Failed    []string
	Unread    int
	Truncated bool
}

// Partial reports whether some of the scope was not read.
func (r LogScopeRead) Partial() bool { return r.Truncated || r.Unread > 0 || len(r.Failed) > 0 }

// ReadLogScope reads at most maxRows of the newest lines across cfg's scope.
// It stops at ctx's deadline and counts what it did not reach.
func ReadLogScope(ctx context.Context, src ScopedLogSource, cfg LogRuleConfig, from, to time.Time, maxRows int) (LogScopeRead, error) {
	var sel LogSelector
	if cfg.Selector != nil {
		sel = *cfg.Selector
	}
	targets, skipped, err := src.LogTargets(ctx, cfg.ScopeSources(), sel)
	if err != nil {
		return LogScopeRead{}, fmt.Errorf("resolve log scope: %w", err)
	}
	out := LogScopeRead{Targets: targets, Unread: skipped}
	newestFirst := func(a, b telemetry.LogEntry) int { return b.Timestamp.Compare(a.Timestamp) }
	for i, t := range targets {
		if ctx.Err() != nil {
			out.Unread += len(targets) - i
			break
		}
		entries, truncated, err := src.ReadLogTarget(ctx, t, from, to, cfg.Query, maxRows)
		if err != nil && len(entries) == 0 {
			out.Failed = append(out.Failed, t.Name())
			continue
		}
		out.Truncated = out.Truncated || truncated
		kept := 0
		for _, e := range entries {
			if t.Source == LogSourceSyslog {
				if len(sel.Devices) > 0 && !slices.Contains(sel.Devices, e.ContainerID) {
					continue
				}
				e.ResourceID = t.Source + " " + e.ContainerID
			} else {
				e.ResourceID = t.Name()
			}
			out.Entries = append(out.Entries, e)
			kept++
		}
		if kept == 0 {
			out.Silent = append(out.Silent, t.Name())
		}
		// Keep memory near the row limit instead of holding every stream.
		if len(out.Entries) > 2*maxRows {
			slices.SortStableFunc(out.Entries, newestFirst)
			out.Entries, out.Truncated = out.Entries[:maxRows], true
		}
	}
	slices.SortStableFunc(out.Entries, newestFirst)
	if len(out.Entries) > maxRows {
		out.Entries, out.Truncated = out.Entries[:maxRows], true
	}
	slices.Reverse(out.Entries)
	if len(targets) > 0 && len(out.Failed) == len(targets) {
		return out, errors.New("no log source could be read")
	}
	return out, nil
}

const maxScopeNames = 3

func scopeNames(names []string) string {
	if len(names) <= maxScopeNames {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:maxScopeNames], ", "), len(names)-maxScopeNames)
}

// logSearchLink points at the log search for the evaluated window.
func logSearchLink(base string, cfg LogRuleConfig, from, to time.Time) string {
	if base == "" {
		return ""
	}
	q := url.Values{
		"q":      {cfg.Query},
		"level":  {cfg.Level},
		"source": {cfg.ScopeSources()[0]},
		"from":   {from.UTC().Format(time.RFC3339)},
		"to":     {to.UTC().Format(time.RFC3339)},
	}
	return strings.TrimRight(base, "/") + "/log-search?" + q.Encode()
}

// EvaluateScopedLogRule is EvaluateLogRule for a rule that watches a scope.
func EvaluateScopedLogRule(ctx context.Context, src ScopedLogSource, r Rule, policy LogRulePolicy, linkBase string, now time.Time) (Rule, LogRuleResult, error) {
	if r.LogRule == nil {
		return r, LogRuleResult{}, fmt.Errorf("alerting: evaluate rule %q: no log rule config", r.ID)
	}
	cfg := *r.LogRule
	window := min(cfg.Window(), policy.MaxWindow)
	cfg.WindowSeconds = int(window / time.Second)

	// One rule may not outlast its own cadence.
	readCtx, cancel := context.WithTimeout(ctx, policy.EvalEvery)
	defer cancel()
	read, err := ReadLogScope(readCtx, src, cfg, now.Add(-window), now, policy.MaxRows)
	if err != nil {
		return r, LogRuleResult{}, fmt.Errorf("alerting: evaluate rule %q: %w", r.ID, err)
	}
	res, err := MatchLogRule(r.Kind, cfg, read.Entries, read.Truncated, now, policy)
	if err != nil {
		return r, LogRuleResult{}, fmt.Errorf("alerting: evaluate rule %q: %w", r.ID, err)
	}
	var sources []string
	for _, e := range read.Entries {
		if !slices.Contains(sources, e.ResourceID) {
			sources = append(sources, e.ResourceID)
		}
	}
	slices.Sort(sources)
	if res.Satisfied && len(sources) > 0 {
		res.Notice += "; lines read from " + scopeNames(sources)
	}
	if len(read.Targets) == 0 {
		res.Notice += "; nothing matches this scope"
	}
	if len(read.Silent) > 0 {
		res.Notice += "; no lines from " + scopeNames(read.Silent)
	}
	if read.Unread > 0 || len(read.Failed) > 0 {
		res.Notice += fmt.Sprintf("; partial: %d sources not read", read.Unread+len(read.Failed))
	}
	if link := logSearchLink(linkBase, cfg, now.Add(-window), now); link != "" && res.Satisfied {
		res.Notice += "\n" + link
	}
	res.Truncated = read.Partial()
	next := r
	next.LastEvaluatedAt = &now
	v := res.Value
	next.LastValue = &v
	return advanceState(next, r, res.Satisfied, r.ForDuration, now), res, nil
}

package api

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimecve"
	"github.com/glincker/levelrail/internal/store"
)

const (
	doctorRuntimeCVEName     = "Container runtime escapes"
	doctorRuntimeCVEDocsPath = "/doctor"
)

// engineComponentLister is the narrow view of the engine this check needs.
type engineComponentLister interface {
	EngineComponents(ctx context.Context) ([]docker.EngineComponent, string, error)
}

// doctorCheckRuntimeCVE reports this server's runc against the escape
// advisories, plus one row per remote node from its agent report.
func (rt *Router) doctorCheckRuntimeCVE(ctx context.Context) []doctorCheckResource {
	// ref: 2460f8a9aac1
	table, err := runtimecve.Load()
	if err != nil {
		rt.logger.Warn("api: doctor runtime advisories unreadable", slog.String("error", err.Error()))
		return []doctorCheckResource{{Code: "runtime_cve", Name: doctorRuntimeCVEName, Status: doctorStatusUnknown,
			Message: "cannot tell: the advisory data could not be read", Fix: "fix or unset " + runtimecve.EnvFile, DocsPath: doctorRuntimeCVEDocsPath}}
	}
	out := []doctorCheckResource{rt.doctorLocalRuntimeCVE(ctx, table)}
	return append(out, rt.doctorNodeRuntimeCVE(ctx, table)...)
}

func (rt *Router) doctorLocalRuntimeCVE(ctx context.Context, table runtimecve.Table) doctorCheckResource {
	const code = "runtime_cve"
	unknown := func(msg string) doctorCheckResource {
		return doctorCheckResource{Code: code, Name: doctorRuntimeCVEName, Status: doctorStatusUnknown, Message: "cannot tell: " + msg,
			Fix: "run runc --version on the server and compare it with " + table.Source, DocsPath: doctorRuntimeCVEDocsPath}
	}
	lister, ok := rt.dockerPinger.(engineComponentLister)
	if !ok {
		return unknown("the engine does not report its components")
	}
	comps, osName, err := lister.EngineComponents(ctx)
	if err != nil {
		return unknown("the engine components could not be read")
	}
	ver, found, other := docker.RuncComponent(comps)
	if !found {
		if other != "" {
			return unknown("the engine uses " + other + ", which this check does not cover")
		}
		return unknown("the engine does not report a runc version")
	}
	engine, target := docker.AdvisoryTarget(rt.detectRuntimeInfo(ctx).Kind, osName)
	return runtimeVerdict(table, code, doctorRuntimeCVEName, "runc "+ver, runtimecve.Input{Version: ver, Engine: engine, OS: target})
}

// runtimeVerdict is the row for one known runc version; seen names what was read.
func runtimeVerdict(table runtimecve.Table, code, name, seen string, in runtimecve.Input) doctorCheckResource {
	res := table.Assess(in)
	evidence := seen + ", advisory data of " + table.CheckedOn
	switch res.Status {
	case runtimecve.StatusNoneSeen:
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK,
			Message: fmt.Sprintf("runc %s: no escape listed for it in the advisory data of %s", in.Version, table.CheckedOn)}
	case runtimecve.StatusAffected:
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn,
			Message:  fmt.Sprintf("runc %s has known container escapes: %s", in.Version, advisoryList(res.Matched)),
			Evidence: evidence, Fix: runtimeFix(res), DocsPath: doctorRuntimeCVEDocsPath}
	}
	msg := "cannot tell for runc " + in.Version + ": " + res.Reason
	if len(res.Matched) > 0 {
		msg += "; upstream releases of this number are affected by " + advisoryList(res.Matched)
	}
	c := doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: msg,
		Evidence: evidence, DocsPath: doctorRuntimeCVEDocsPath}
	if len(res.Matched) > 0 {
		c.Fix = runtimeFix(res)
	}
	return c
}

func (rt *Router) doctorNodeRuntimeCVE(ctx context.Context, table runtimecve.Table) []doctorCheckResource {
	if rt.nodes == nil {
		return nil
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return []doctorCheckResource{{Code: "runtime_cve_nodes", Name: doctorRuntimeCVEName + " on nodes", Status: doctorStatusUnknown, Message: "cannot tell: nodes could not be listed"}}
	}
	var out []doctorCheckResource
	for i := range nodes {
		n := nodes[i]
		if rt.isLocalNodeRecord(&n) {
			continue
		}
		out = append(out, rt.nodeRuntimeCVE(table, &n))
	}
	return out
}

// nodeRuntimeCVE judges a remote node from its agent's report, which is untrusted.
func (rt *Router) nodeRuntimeCVE(table runtimecve.Table, n *store.Node) doctorCheckResource {
	code, name := "runtime_cve_node_"+n.ID, doctorRuntimeCVEName+" on "+n.Name
	manual := "on " + n.Name + ": run runc --version and compare it with " + table.Source
	unknown := func(msg string) doctorCheckResource {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown,
			Message: "cannot tell: " + msg, Fix: manual, DocsPath: doctorRuntimeCVEDocsPath}
	}
	const unreported = "the agent does not report a runc version"
	if rt.nodeOnb == nil {
		return unknown(unreported)
	}
	st, ok := rt.nodeOnb.src.Get(n.ID)
	if !ok {
		return unknown(unreported)
	}
	if st.Stale(rt.nodeOnb.now()) {
		return unknown("the last agent report is out of date")
	}
	er := st.Report.Facts.Runtime.Sanitized()
	switch {
	case er.Runc == "" && er.OCIRuntime != "":
		return unknown("the engine uses " + er.OCIRuntime + ", which this check does not cover")
	case er.Runc == "":
		return unknown(unreported)
	}
	seen := "runc " + er.Runc
	if er.Containerd != "" {
		seen += ", containerd " + er.Containerd
	}
	c := runtimeVerdict(table, code, name, seen, runtimecve.Input{Version: er.Runc, Engine: er.Engine, OS: er.OS})
	switch {
	case c.Fix != "":
		c.Fix = "on " + n.Name + ": " + c.Fix
	case c.Status == doctorStatusUnknown:
		c.Fix = manual
	}
	return c
}

func advisoryList(list []runtimecve.Advisory) string {
	parts := make([]string, len(list))
	for i, a := range list {
		parts[i] = a.ID + " (" + a.Summary
		if a.Condition != "" {
			parts[i] += ", " + a.Condition
		}
		parts[i] += ")"
	}
	return strings.Join(parts, ", ")
}

func runtimeFix(res runtimecve.Result) string {
	want := "runc " + res.Target + " or a distribution build with the same fixes"
	if res.Command == "" {
		return "upgrade to " + want + ", then check with runc --version"
	}
	return res.Command + " (needs " + want + "; check with runc --version)"
}

package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/nodecapacity"
	"github.com/glincker/levelrail/internal/store"
)

// buildRunnerNodeSource lists the control plane and every build node with the facts routing and the runner view need.
func buildRunnerNodeSource(db *store.DB, agentRegistry *agent.Registry, reports *agent.HostReportStore) build.NodeSource {
	thresholds := nodecapacity.ThresholdsFromEnv(os.LookupEnv)
	dispatcher := agent.NewBuildDispatcher(agentRegistry)
	return func(ctx context.Context) ([]build.NodeInfo, error) {
		nodes, err := db.ListNodes(ctx)
		if err != nil {
			return nil, fmt.Errorf("list nodes: %w", err)
		}
		labels, err := db.ListNodeLabels(ctx)
		if err != nil {
			return nil, fmt.Errorf("list node labels: %w", err)
		}
		trust, err := db.ListNodeBuildTrust(ctx)
		if err != nil {
			return nil, fmt.Errorf("list node build trust: %w", err)
		}
		infos := make([]build.NodeInfo, 0, len(nodes)+1)
		infos = append(infos, build.NodeInfo{
			Name: "control plane", Local: true, Online: true, AcceptsBuildWorkloads: true,
			Arch: build.HostPlatform(), CPUCores: runtime.NumCPU(), Pressure: build.LocalPressure(),
		})
		for _, n := range nodes {
			info := build.NodeInfo{
				ID: n.ID, Name: n.Name, AcceptsBuildWorkloads: n.AcceptsBuildWorkloads,
				Draining: !n.Schedulable, Labels: labels[n.ID], Pressure: build.PressureUnknown, Trust: trust[n.ID],
				OwnerID: labels[n.ID][api.NodeLabelBuilderOwner], TeamID: labels[n.ID][api.NodeLabelBuilderTeam],
				Elastic: labels[n.ID][api.ElasticLabelKey] == api.ElasticLabelValue,
			}
			if _, err := agentRegistry.Get(n.ID); err == nil {
				info.Online = true
				info.Drivers = dispatcher.BuildDrivers(n.ID)
			}
			if n.LastSeenAt != nil {
				info.LastSeen = *n.LastSeenAt
			}
			if n.AgentOS != "" && n.AgentArch != "" {
				info.Arch = n.AgentOS + "/" + n.AgentArch
			}
			if reports != nil {
				if rep, ok := reports.Get(n.ID); ok {
					info.CPUCores = int(rep.CPUCores)
					info.DiskFreeBytes = int64(min(rep.DiskFreeBytes, math.MaxInt64))
					info.Pressure = nodePressure(nodecapacity.Evaluate(nodecapacity.Sample{
						DiskTotal: rep.DiskTotalBytes, DiskFree: rep.DiskFreeBytes,
						InodesTotal: rep.DiskInodesTotal, InodesFree: rep.DiskInodesFree,
						MemTotal: rep.MemoryTotalBytes, MemAvail: rep.MemoryAvailableBytes,
						SwapTotal: rep.SwapTotalBytes, SwapFree: rep.SwapFreeBytes,
					}, thresholds).Worst)
				}
			}
			infos = append(infos, info)
		}
		return infos, nil
	}
}

func nodePressure(l nodecapacity.Level) string {
	switch l {
	case nodecapacity.LevelOK:
		return build.PressureOK
	case nodecapacity.LevelWarn:
		return build.PressureWarn
	case nodecapacity.LevelCritical:
		return build.PressureCritical
	}
	return build.PressureUnknown
}

const runnerAffinityHistory = 20

// buildRunnerQuery adds what is known about an app: its runner preference, where it last built and which architecture it runs on.
func buildRunnerQuery(db *store.DB) func(ctx context.Context, app string) build.Query {
	return func(ctx context.Context, app string) build.Query {
		q := build.Query{App: app}
		if app == "" {
			return q
		}
		if p, ok, err := db.GetBuildRunnerPref(ctx, app); err == nil && ok {
			q.Mode = p.Mode
			if p.Pinned {
				q.Pinned = p.NodeID
			} else {
				q.Preferred = p.NodeID
			}
			q.Labels = parseRunnerLabels(p.Labels)
		}
		if runs, err := db.ListBuildRuns(ctx, app, runnerAffinityHistory); err == nil {
			for _, r := range runs {
				if r.Status == string(build.RunSuccess) && r.NodeID != "" {
					q.LastNode = r.NodeID
					break
				}
			}
		}
		if o, err := db.OwnerOfApp(ctx, app); err == nil && o != nil {
			q.AppTeamID = o.TeamID
			if ms, err := db.ListTeamMembers(ctx, o.TeamID); err == nil {
				q.AppTeamMembers = developerMemberIDs(ms)
			}
		}
		if env, err := db.EnvironmentOfApp(ctx, app); err == nil && env != nil {
			q.EnvKind = env.Kind
			if allowed, err := db.GetEnvironmentBuilders(ctx, env.ID); err == nil {
				q.AllowedBuilders = allowed
			}
		}
		q.TargetArch = targetArch(ctx, db, app)
		if svc, err := db.GetDesiredService(ctx, app); err == nil && svc != nil {
			q.TargetNode, q.TargetLocal = svc.NodeID, svc.NodeID == ""
		}
		return q
	}
}

// targetArch is the architecture of the node the app is placed on, empty when unknown.
func targetArch(ctx context.Context, db *store.DB, app string) string {
	svc, err := db.GetDesiredService(ctx, app)
	if err != nil || svc == nil {
		return ""
	}
	if svc.NodeID == "" {
		return build.ContainerPlatform(build.HostPlatform())
	}
	n, err := db.GetNode(ctx, svc.NodeID)
	if err != nil || n.AgentOS == "" || n.AgentArch == "" {
		return ""
	}
	return build.ContainerPlatform(n.AgentOS + "/" + n.AgentArch)
}

func parseRunnerLabels(in []string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for _, l := range in {
		k, v, _ := strings.Cut(l, "=")
		out[k] = v
	}
	return out
}

// developerMemberIDs lists members who may deploy; viewers never count as a builder's owner.
func developerMemberIDs(ms []store.TeamMember) []string {
	var ids []string
	for _, m := range ms {
		if store.TeamRoleAtLeast(m.Role, store.TeamRoleDeveloper) {
			ids = append(ids, m.UserID)
		}
	}
	return ids
}

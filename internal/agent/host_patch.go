package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/hostpatch"
	"github.com/glincker/levelrail/internal/lazyre"
)

// CapHostPatch means the agent previews and installs OS updates on its own host.
const CapHostPatch = "host_patch"

const (
	// EnvOSUpdates set to "off" on a node makes its agent refuse OS updates whatever the control plane says.
	EnvOSUpdates = "APP_AGENT_OS_UPDATES"
	// EnvOSUpdateTimeout bounds the package manager simulations; an install is never signalled.
	EnvOSUpdateTimeout = "APP_AGENT_OS_UPDATE_TIMEOUT"

	defaultOSUpdateTimeout = 10 * time.Minute
	hostPatchStem          = "node-os"
	hostPatchUnitProps     = "LoadState,ActiveState,SubState,Result,ExecMainStatus"
	maxHostPatchTailLines  = 500
	maxHostPatchRuns       = 8
)

var (
	hostPatchRunID       = regexp.MustCompile(`^[0-9a-f]{16}$`)
	hostPatchFingerprint = lazyre.New(`^[0-9a-f]{64}$`)
	hostPatchUnit        = regexp.MustCompile(`^` + hostPatchStem + `-patch-[0-9a-f]{16}\.service$`)
)

type hostPatcher struct {
	runner hostpatch.Runner
	goos   string
	env    func(string) string

	// mu serializes apply and status so two installs can never start.
	mu       sync.Mutex
	finished map[string]hostpatch.Run
	reboot   map[string]bool
}

func newHostPatcher(r hostpatch.Runner) *hostPatcher {
	// ref: 0011dad38b2d
	return &hostPatcher{runner: r, goos: runtime.GOOS, env: os.Getenv, finished: map[string]hostpatch.Run{}, reboot: map[string]bool{}}
}

var nodeHostPatcher = newHostPatcher(hostpatch.SystemRunner{})

func executeHostPatch(ctx context.Context, req *agentpb.HostPatchRequest) (*agentpb.HostPatchResponse, error) {
	var in hostpatch.Request
	dec := json.NewDecoder(bytes.NewReader(req.GetBody()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return nil, fmt.Errorf("agent: os update request: %w", err)
	}
	out, err := nodeHostPatcher.handle(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("agent: os update: %w", err)
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("agent: os update response: %w", err)
	}
	return &agentpb.HostPatchResponse{Body: body}, nil
}

func refusePatch(code, msg string) hostpatch.Response {
	return hostpatch.Response{Code: code, Message: msg}
}

func (h *hostPatcher) handle(ctx context.Context, in hostpatch.Request) (hostpatch.Response, error) {
	switch {
	case strings.EqualFold(h.env(EnvOSUpdates), "off"):
		return refusePatch(hostpatch.CodeDisabled, "OS updates are turned off on this server by "+EnvOSUpdates), nil
	case h.goos != "linux":
		return refusePatch(hostpatch.CodeUnsupported, "OS updates are supported on Linux servers only"), nil
	case h.runner.FileExists("/.dockerenv") || h.runner.FileExists("/run/.containerenv"):
		// A containerized agent would update its own image, not the server.
		return refusePatch(hostpatch.CodeUnsupported, "this server's agent runs in a container, so it cannot update the server"), nil
	}
	switch in.Verb {
	case hostpatch.VerbPreview:
		return h.preview(ctx, in)
	case hostpatch.VerbApply:
		return h.apply(ctx, in)
	case hostpatch.VerbStatus:
		return h.status(ctx, in)
	}
	return hostpatch.Response{}, fmt.Errorf("unknown verb %q", in.Verb)
}

func (h *hostPatcher) timeout() time.Duration {
	if d, err := time.ParseDuration(h.env(EnvOSUpdateTimeout)); err == nil && d > 0 {
		return d
	}
	return defaultOSUpdateTimeout
}

func (h *hostPatcher) plan(ctx context.Context, includeAll, refresh bool) (hostpatch.Plan, string, error) {
	manager, bin, err := hostpatch.DetectManager(h.runner)
	if err != nil {
		return hostpatch.Plan{}, "", err
	}
	all, err := hostpatch.Simulate(ctx, h.runner, manager, bin, refresh)
	if err != nil {
		return hostpatch.Plan{}, "", err
	}
	apply, held, other := hostpatch.SplitPlan(all, includeAll)
	out := hostpatch.Plan{Manager: manager, Packages: apply, Held: held, OtherAvailable: other,
		Fingerprint:       hostpatch.Fingerprint(manager, includeAll, apply, held),
		RebootRequiredNow: manager == hostpatch.ManagerAPT && h.runner.FileExists(hostpatch.AptRebootMarkerPath)}
	for _, p := range apply {
		out.RebootLikely = out.RebootLikely || p.Kernel
	}
	return out, bin, nil
}

func (h *hostPatcher) preview(ctx context.Context, in hostpatch.Request) (hostpatch.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, h.timeout())
	defer cancel()
	if in.Refresh {
		busy, err := h.busy(ctx)
		if err != nil {
			return hostpatch.Response{}, err
		}
		if busy {
			return refusePatch(hostpatch.CodeBusy, "an update is already installing on this server"), nil
		}
	}
	plan, _, err := h.plan(ctx, in.IncludeAll, in.Refresh)
	if errors.Is(err, hostpatch.ErrNoManager) {
		return refusePatch(hostpatch.CodeNoManager, err.Error()), nil
	}
	if err != nil {
		return hostpatch.Response{}, err
	}
	return hostpatch.Response{Plan: &plan}, nil
}

// query runs a short, bounded systemctl or journalctl call.
func (h *hostPatcher) query(ctx context.Context, bin string, args ...string) ([]byte, error) {
	qctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), h.timeout())
	defer cancel()
	out, code, err := h.runner.Run(qctx, nil, bin, args...)
	if err == nil && code != 0 {
		err = fmt.Errorf("%s exited with code %d", bin, code)
	}
	return out, err
}

func (h *hostPatcher) unitState(ctx context.Context, unit string) (hostpatch.UnitState, error) {
	out, err := h.query(ctx, hostpatch.BinSystemctl, "show", "--property="+hostPatchUnitProps, "--", unit)
	if err != nil {
		return hostpatch.UnitState{}, err
	}
	return hostpatch.ParseUnitShow(string(out)), nil
}

// busy asks systemd rather than memory, so an agent restart cannot forget a running install.
func (h *hostPatcher) busy(ctx context.Context) (bool, error) {
	if !h.runner.UnderSystemd() {
		return false, nil
	}
	out, err := h.query(ctx, hostpatch.BinSystemctl, "list-units", "--all", "--plain", "--no-legend", "--type=service", "--", hostPatchStem+"-patch-*")
	if err != nil {
		return false, fmt.Errorf("list install units: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || !hostPatchUnit.MatchString(f[0]) {
			continue
		}
		st, err := h.unitState(ctx, f[0])
		if err != nil {
			return false, fmt.Errorf("read install unit: %w", err)
		}
		if !st.Done {
			return true, nil
		}
	}
	return false, nil
}

func (h *hostPatcher) apply(ctx context.Context, in hostpatch.Request) (hostpatch.Response, error) {
	if !hostPatchRunID.MatchString(in.RunID) || !hostPatchFingerprint.MatchString(in.Fingerprint) {
		return hostpatch.Response{}, errors.New("apply needs a run id and the preview fingerprint")
	}
	if !h.runner.UnderSystemd() {
		return refusePatch(hostpatch.CodeNeedsSystemd, "installing needs the agent to run under systemd, so the upgrade survives an agent restart"), nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	busy, err := h.busy(ctx)
	if err != nil {
		return hostpatch.Response{}, err
	}
	if busy {
		return refusePatch(hostpatch.CodeBusy, "an update is already installing on this server"), nil
	}
	sctx, cancel := context.WithTimeout(ctx, h.timeout())
	defer cancel()
	plan, bin, err := h.plan(sctx, in.IncludeAll, false)
	if err != nil {
		return hostpatch.Response{}, err
	}
	if plan.Fingerprint != in.Fingerprint {
		return refusePatch(hostpatch.CodeStale, "the package list changed since the preview"), nil
	}
	if len(plan.Packages) == 0 {
		return refusePatch(hostpatch.CodeNothing, "the preview has no packages to install"), nil
	}
	install := hostpatch.InstallArgv(plan.Manager, bin, plan.Packages)
	sim := hostpatch.InstallSimArgv(plan.Manager, install)
	out, code, err := h.runner.Run(sctx, nil, sim[0], sim[1:]...)
	if err != nil {
		return refusePatch(hostpatch.CodeSimulationFailed, "the install simulation could not run"), nil
	}
	names := make([]string, 0, len(plan.Packages))
	for _, p := range plan.Packages {
		names = append(names, p.Name)
	}
	extras, ok := hostpatch.SimulationExtras(plan.Manager, string(out), code, names)
	if !ok {
		return refusePatch(hostpatch.CodeSimulationFailed, "the install simulation failed: "+hostpatch.LastLines(string(out), 5)), nil
	}
	if len(extras) > 0 {
		return refusePatch(hostpatch.CodeMismatch, "the install would also change packages outside the preview: "+strings.Join(extras, ", ")), nil
	}
	unit := hostpatch.UnitName(hostPatchStem, in.RunID)
	// Background: the unit must not be tied to the session that asked for it.
	started, code, err := h.runner.Run(context.Background(), nil, hostpatch.BinSystemdRun, hostpatch.SystemdRunArgv(unit, "OS package updates", install)...)
	if err != nil || code != 0 {
		return hostpatch.Response{Run: &hostpatch.Run{ID: in.RunID, Status: hostpatch.RunFailed, ExitCode: code,
			Error: "could not start the upgrade unit " + unit, OutputTail: hostpatch.LastLines(string(started), 5)}}, nil
	}
	if len(h.reboot) >= maxHostPatchRuns {
		clear(h.reboot)
	}
	h.reboot[in.RunID] = plan.RebootLikely
	return hostpatch.Response{Run: &hostpatch.Run{ID: in.RunID, Status: hostpatch.RunRunning}}, nil
}

func (h *hostPatcher) status(ctx context.Context, in hostpatch.Request) (hostpatch.Response, error) {
	if !hostPatchRunID.MatchString(in.RunID) {
		return hostpatch.Response{}, errors.New("status needs a run id")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if run, ok := h.finished[in.RunID]; ok {
		return hostpatch.Response{Run: &run}, nil
	}
	unit := hostpatch.UnitName(hostPatchStem, in.RunID)
	st, err := h.unitState(ctx, unit)
	if err != nil {
		return hostpatch.Response{}, err
	}
	if !st.Done {
		return hostpatch.Response{Run: &hostpatch.Run{ID: in.RunID, Status: hostpatch.RunRunning}}, nil
	}
	run := hostpatch.Run{ID: in.RunID, Status: hostpatch.RunSucceeded, ExitCode: st.ExitCode}
	switch {
	case st.Lost:
		run.Status, run.Error = hostpatch.RunFailed, "the upgrade unit's final status was lost"
	case st.ExitCode != 0:
		run.Status, run.Error = hostpatch.RunFailed, fmt.Sprintf("the package manager exited with code %d", st.ExitCode)
	}
	lines := strconv.Itoa(min(max(in.OutputLines, 1), maxHostPatchTailLines))
	logs, _ := h.query(ctx, hostpatch.BinJournalctl, "--unit="+unit, "--output=cat", "--no-pager", "--lines="+lines)
	run.OutputTail = hostpatch.MaskOutput(strings.TrimRight(string(logs), "\n"))
	_, _ = h.query(ctx, hostpatch.BinSystemctl, "stop", "--quiet", "--", unit)
	_, _ = h.query(ctx, hostpatch.BinSystemctl, "reset-failed", "--quiet", "--", unit)
	if run.Status == hostpatch.RunSucceeded {
		run.RebootRequired = h.reboot[in.RunID] || h.runner.FileExists(hostpatch.AptRebootMarkerPath)
		sctx, cancel := context.WithTimeout(ctx, h.timeout())
		defer cancel()
		if after, _, err := h.plan(sctx, true, false); err == nil {
			c := hostpatch.Counts{Total: len(after.Packages)}
			for _, p := range after.Packages {
				if p.Security {
					c.Security++
				}
			}
			run.After = &c
		}
	}
	delete(h.reboot, in.RunID)
	if len(h.finished) >= maxHostPatchRuns {
		clear(h.finished)
	}
	h.finished[in.RunID] = run
	return hostpatch.Response{Run: &run}, nil
}

// HostPatchSupported reports whether this node's agent knows the OS update verbs.
func (t *GRPCTransport) HostPatchSupported() bool { return t.caps.has(CapHostPatch) }

// HostPatch previews, applies or polls OS updates on the node.
func (t *GRPCTransport) HostPatch(ctx context.Context, in hostpatch.Request) (hostpatch.Response, error) {
	var out hostpatch.Response
	if !t.HostPatchSupported() {
		return out, ErrAgentLacksCapability
	}
	body, err := json.Marshal(in)
	if err != nil {
		return out, fmt.Errorf("agent: os update: %w", err)
	}
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{Op: &agentpb.AgentRequest_HostPatch{HostPatch: &agentpb.HostPatchRequest{Body: body}}})
	if err != nil {
		return out, fmt.Errorf("agent: os update: %w", err)
	}
	r := resp.GetHostPatch()
	if r == nil {
		return out, ReplyLost(errors.New("agent: os update: empty response"))
	}
	if err := json.Unmarshal(r.GetBody(), &out); err != nil {
		return out, ReplyLost(fmt.Errorf("agent: os update: %w", err))
	}
	return out, nil
}

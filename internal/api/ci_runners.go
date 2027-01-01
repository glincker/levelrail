package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/ghrunner"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/nodepreflight"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// Audit actions for CI runners.
const (
	AuditActionCIRunnerStart   = "ci_runner.start"
	AuditActionCIRunnerFinish  = "ci_runner.finish"
	AuditActionCIRunnerRefused = "ci_runner.refused"
)

const (
	// ciRunnerEgressPoll paces the wait for the egress block to be installed.
	ciRunnerEgressPoll = 500 * time.Millisecond
	// ciRunnerStartSlack covers the image pull on top of the runner's own time limit.
	ciRunnerStartSlack   = 10 * time.Minute
	ciRunnerCallTimeout  = 30 * time.Second
	ciRunnerMaxLogOutput = 1024
)

// ciRunnerEgressBudget bounds that wait, a variable so tests need not sit it out.
var ciRunnerEgressBudget = time.Minute

// ciRunnerClient is the runner registration surface of the GitHub client.
type ciRunnerClient interface {
	GetRepo(ctx context.Context, instanceURL, token, owner, repo string) (githubapp.Repo, error)
	GenerateJITRunnerConfig(ctx context.Context, instanceURL, token, owner, repo, name string, labels []string) (githubapp.JITRunner, error)
	DeleteRunner(ctx context.Context, instanceURL, token, owner, repo string, id int64) error
	GetRunHeadRepo(ctx context.Context, instanceURL, token, owner, repo string, runID int64) (string, error)
}

type ciRunnerConfig struct {
	enabled     bool
	node, label string
	repos       []string
	limits      ghrunner.Limits
}

// ciRunnerConfig reads the live settings; any unreadable value is an error so nothing starts.
func (rt *Router) ciRunnerConfig(ctx context.Context) (ciRunnerConfig, error) {
	// ref: 0bf0224de5d3
	s := rt.runtimeSettings
	var errs []error
	str := func(key string) string {
		v, err := s.StringChecked(ctx, key)
		errs = append(errs, err)
		return v
	}
	repos, err := s.ListChecked(ctx, runtimesettings.KeyCIRunnersRepositories)
	cfg := ciRunnerConfig{
		enabled: str(runtimesettings.KeyCIRunnersEnabled) == "true",
		node:    str(runtimesettings.KeyCIRunnersNode),
		label:   str(runtimesettings.KeyCIRunnersLabel),
		repos:   repos,
		limits: ghrunner.Limits{
			Image:    str(runtimesettings.KeyCIRunnersImage),
			CPUs:     s.Limit(ctx, runtimesettings.KeyCIRunnersCPUs),
			MemoryMB: s.Limit(ctx, runtimesettings.KeyCIRunnersMemoryMB),
			PIDs:     s.Limit(ctx, runtimesettings.KeyCIRunnersPIDs),
			Timeout:  s.Duration(ctx, runtimesettings.KeyCIRunnersTimeout),
		},
	}
	errs = append(errs, err)
	if cfg.limits.Timeout < time.Minute {
		errs = append(errs, errors.New("runner time limit is below one minute"))
	}
	return cfg, errors.Join(errs...)
}

// ciRunnerRefusal says why a job that asked for the label must not run here, empty when it may.
func (rt *Router) ciRunnerRefusal(ctx context.Context, cfg ciRunnerConfig, job ghrunner.Job) string {
	if !cfg.enabled {
		return "CI runners are off"
	}
	if !job.Private {
		return "the repository is not private"
	}
	if !slices.ContainsFunc(cfg.repos, func(r string) bool { return strings.EqualFold(r, job.Repo) }) {
		return "the repository is not on the runner list"
	}
	if cfg.node == "" || rt.nodes == nil {
		return "no build node is set"
	}
	if cfg.node == localNodeLabel || strings.HasPrefix(cfg.node, runtimesettings.CIRunnerLocalNodePrefix) {
		return "the control plane node cannot run CI runners"
	}
	node, err := rt.nodes.GetNode(ctx, cfg.node)
	if err != nil || node == nil {
		return "the build node was not found"
	}
	if node.Role == store.NodeRoleClusterAgent || !node.AcceptsBuildWorkloads || !node.Schedulable {
		return "the node does not take build workloads"
	}
	if rt.isLocalNodeRecord(node) {
		return "the control plane node cannot run CI runners"
	}
	if node.AcceptsAppWorkloads {
		return "the node also runs apps, a build only node is needed"
	}
	if tier, ok := rt.nodeBuildTrusts(ctx)[node.ID]; !ok || tier == store.BuildTrustPersonal {
		return "the node is a personal builder or its trust tier is unknown"
	}
	if node.AgentOS != "" && node.AgentOS != "linux" {
		return "the node is not linux"
	}
	if !ghrunner.Satisfiable(job.Labels, cfg.label, node.AgentArch) {
		return "the job asks for labels this runner cannot meet"
	}
	return ""
}

// processWorkflowJob handles a signature verified workflow_job delivery.
func (rt *Router) processWorkflowJob(ctx context.Context, conn store.GitHubAppConnection, body []byte) (status int, message string) {
	job, err := ghrunner.ParseJob(body)
	if err != nil {
		return http.StatusBadRequest, "malformed payload"
	}
	var cfg ciRunnerConfig
	switch job.Action {
	case "queued":
		cfg, err = rt.ciRunnerConfig(ctx)
		if err != nil {
			rt.logger.Warn("api: ci runners: settings unreadable, no runner started", slog.String("error", err.Error()))
			return http.StatusOK, "ignored: runner settings unreadable\n"
		}
		if !cfg.enabled || !ghrunner.Wants(job.Labels, cfg.label) {
			return http.StatusOK, "ignored: no runner for this job\n"
		}
	case "in_progress", "completed":
	default:
		return http.StatusOK, "ignored: job action not handled\n"
	}
	owner, _, ok := strings.Cut(job.Repo, "/")
	if !ok {
		return http.StatusBadRequest, "malformed payload"
	}
	owns, err := rt.githubAppInstallationOwns(ctx, conn, job.InstallationID, owner)
	if err != nil {
		rt.logger.Error("api: ci runners: installation lookup failed", slog.String("error", err.Error()))
		return http.StatusInternalServerError, "lookup failed"
	}
	if !owns {
		return http.StatusOK, githubHookIgnored
	}
	switch job.Action {
	case "in_progress":
		if id, ok := ghrunner.LaunchedFor(job.RunnerName); ok {
			// GitHub assigns by label, so the job picked up may not be the one that was checked.
			if id != job.ID && !rt.pickedCIJobTrusted(ctx, job) {
				rt.stopCIRunner(ctx, id, job)
				return http.StatusOK, "runner stopped\n"
			}
			rt.ciRunners.Started(id, job.ID)
		}
		return http.StatusOK, "noted\n"
	case "completed":
		rt.ciRunners.Completed(job.ID, job.RunnerName == "")
		return http.StatusOK, "noted\n"
	}
	if why := rt.ciRunnerRefusal(ctx, cfg, job); why != "" {
		rt.auditCIRunner(ctx, AuditActionCIRunnerRefused, job, map[string]any{"reason": why})
		return http.StatusOK, "ignored: " + why + "\n"
	}
	// Before the body is claimed, so a redelivery can retry.
	if err := rt.recoverCIRunners(ctx, cfg); err != nil {
		rt.auditCIRunner(ctx, AuditActionCIRunnerRefused, job, map[string]any{"reason": "leftover runners could not be checked: " + err.Error()})
		return http.StatusOK, "ignored: leftover runners could not be checked\n"
	}
	key := webhookBodyKey(githubHookScope, "", body)
	if !rt.webhookBodies.claim(key, time.Now(), rt.webhookReplayWindow(ctx)) {
		return http.StatusOK, webhookNoteReplayedBody + "\n"
	}
	got := rt.ciRunners.Submit(job.ID, rt.ciRunnerLimit, func(runCtx context.Context) {
		// A runner that never started lets GitHub redeliver the job; a canceled one does not.
		if !rt.runCIRunner(runCtx, job) && runCtx.Err() == nil {
			rt.webhookBodies.release(key)
		}
	})
	if got == ghrunner.Full {
		rt.webhookBodies.release(key)
		rt.auditCIRunner(ctx, AuditActionCIRunnerRefused, job, map[string]any{"reason": "the runner queue is full"})
	}
	return http.StatusAccepted, "runner " + string(got) + "\n"
}

func (rt *Router) ciRunnerLimit() int {
	return rt.runtimeSettings.Limit(context.Background(), runtimesettings.KeyCIRunnersMax)
}

func (rt *Router) ciRunnerToken(ctx context.Context, owner, repo string) (string, error) {
	tok, err := rt.mintGitHubAppRepoToken(ctx, owner, repo, map[string]string{"administration": "write", "actions": "read", "metadata": "read"})
	if err != nil {
		return "", fmt.Errorf("token with the repository Administration write and Actions read permissions: %w", err)
	}
	return tok, nil
}

// ciRunnerOwnCode reports whether GitHub confirms the job's code is from its own repository, not a fork.
func ciRunnerOwnCode(ctx context.Context, client ciRunnerClient, instanceURL, token string, job ghrunner.Job) bool {
	owner, repo, _ := strings.Cut(job.Repo, "/")
	if job.RunID <= 0 {
		return false
	}
	head, err := client.GetRunHeadRepo(ctx, instanceURL, token, owner, repo, job.RunID)
	return err == nil && strings.EqualFold(head, job.Repo)
}

// pickedCIJobTrusted checks a job a runner picked up; anything unconfirmed is not trusted.
func (rt *Router) pickedCIJobTrusted(ctx context.Context, job ghrunner.Job) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ciRunnerCallTimeout)
	defer cancel()
	client, ok := rt.githubAppClient.(ciRunnerClient)
	if !ok || !job.Private {
		return false
	}
	owner, repo, _ := strings.Cut(job.Repo, "/")
	instanceURL, _, _, err := rt.githubAppInstallationFor(ctx, owner)
	if err != nil {
		return false
	}
	token, err := rt.ciRunnerToken(ctx, owner, repo)
	return err == nil && ciRunnerOwnCode(ctx, client, instanceURL, token, job)
}

// stopCIRunner kills the runner that took an untrusted job. The container is also removed
// by name, because the pool forgets its runners when the control plane restarts.
func (rt *Router) stopCIRunner(ctx context.Context, launchedFor int64, job ghrunner.Job) {
	rt.ciRunners.Stop(launchedFor)
	rt.auditCIRunner(ctx, AuditActionCIRunnerRefused, job, map[string]any{
		"reason": "the runner picked up a job not confirmed to be from this repository, runner stopped", "runner": job.RunnerName,
	})
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ciRunnerCallTimeout)
	defer cancel()
	id, err := rt.runtimeSettings.StringChecked(ctx, runtimesettings.KeyCIRunnersNode)
	if err == nil && id == "" {
		err = errors.New("no build node is set")
	}
	var node docker.Runtime
	if err == nil {
		node, err = rt.execRuntimeFor(id)
	}
	if err == nil {
		err = node.Remove(ctx, job.RunnerName, true)
	}
	if err != nil {
		rt.logger.Warn("api: ci runner container not removed", slog.String("runner", job.RunnerName), slog.String("error", err.Error()))
	}
}

// runCIRunner runs one runner container to the end and reports whether it got as far as
// running it. Settings are read again because the job may have waited.
func (rt *Router) runCIRunner(ctx context.Context, job ghrunner.Job) (started bool) {
	fail := func(why string) {
		rt.logger.Warn("api: ci runner not run", slog.String("repo", job.Repo), slog.Int64("job_id", job.ID), slog.String("reason", why))
		rt.auditCIRunner(ctx, AuditActionCIRunnerRefused, job, map[string]any{"reason": why})
	}
	cfg, err := rt.ciRunnerConfig(ctx)
	if err != nil {
		fail("runner settings unreadable")
		return false
	}
	if why := rt.ciRunnerRefusal(ctx, cfg, job); why != "" {
		fail(why)
		return false
	}
	client, ok := rt.githubAppClient.(ciRunnerClient)
	if !ok {
		fail("the GitHub client cannot register runners")
		return false
	}
	owner, repo, _ := strings.Cut(job.Repo, "/")
	instanceURL, _, _, err := rt.githubAppInstallationFor(ctx, owner)
	if err != nil {
		fail(err.Error())
		return false
	}
	token, err := rt.ciRunnerToken(ctx, owner, repo)
	if err != nil {
		fail(err.Error())
		return false
	}
	// The payload's private flag is not enough: the repository may have been made public since.
	info, err := client.GetRepo(ctx, instanceURL, token, owner, repo)
	if err != nil || !info.Private {
		fail("GitHub did not confirm the repository is private")
		return false
	}
	if !ciRunnerOwnCode(ctx, client, instanceURL, token, job) {
		fail("GitHub did not confirm the run's code comes from this repository, not a fork")
		return false
	}
	node, err := rt.execRuntimeFor(cfg.node)
	if err != nil {
		fail("build node unreachable: " + err.Error())
		return false
	}
	record, err := rt.nodes.GetNode(ctx, cfg.node)
	if err != nil {
		fail("the build node was not found")
		return false
	}
	block, err := rt.ciRunnerBlockList(ctx, record)
	if err != nil {
		fail("egress block incomplete: " + err.Error())
		return false
	}
	var suffix [4]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		fail(err.Error())
		return false
	}
	name := ghrunner.RunnerName(job.ID, hex.EncodeToString(suffix[:]))
	holder, closeNetwork, err := isolateCIRunner(ctx, node, name, block, cfg.limits.Timeout+ciRunnerStartSlack)
	defer closeNetwork()
	if err != nil {
		fail("egress block not applied: " + err.Error())
		return false
	}
	jit, err := client.GenerateJITRunnerConfig(ctx, instanceURL, token, owner, repo, name, job.Labels)
	if err != nil {
		fail("runner registration: " + err.Error())
		return false
	}
	secretmask.AddOwned("ci-runner:jit", jit.Encoded)
	defer rt.deleteCIRunner(ctx, client, instanceURL, owner, repo, jit.ID)
	rt.auditCIRunner(ctx, AuditActionCIRunnerStart, job, map[string]any{"runner": name, "node": cfg.node})

	runCtx, cancel := context.WithTimeout(ctx, cfg.limits.Timeout+ciRunnerStartSlack)
	defer cancel()
	out, err := docker.RunToCompletionVia(runCtx, node, ghrunner.Spec(name, holder, jit.Encoded, cfg.limits), ciRunnerMaxLogOutput)
	detail := map[string]any{"runner": name, "node": cfg.node, "exit_code": out.ExitCode, "oom_killed": out.OOMKilled}
	if err != nil {
		detail["error"] = secretmask.Mask(err.Error())
	}
	rt.auditCIRunner(ctx, AuditActionCIRunnerFinish, job, detail)
	return true
}

// ciRunnerBlockList is every address the build node is known by. It fails when the list
// could be missing one.
func (rt *Router) ciRunnerBlockList(ctx context.Context, node *store.Node) ([]string, error) {
	fs, ok := rt.nodes.(nodeFactsStore)
	if !ok {
		return nil, errors.New("node facts are unavailable")
	}
	rows, err := fs.ListNodeFacts(ctx)
	if err != nil {
		return nil, fmt.Errorf("node facts unreadable: %w", err)
	}
	var interfaces []store.NodeInterface
	for _, r := range rows {
		if r.NodeID == node.ID {
			interfaces = r.Facts.Interfaces
		}
	}
	if len(interfaces) == 0 {
		return nil, errors.New("the build node has reported no network interfaces")
	}
	if len(interfaces) >= nodepreflight.MaxInterfaces {
		return nil, errors.New("the build node's interface list is full and may be truncated")
	}
	remote := rt.agentSessionDials()[node.ID].RemoteIP
	if remote == "" {
		return nil, errors.New("the build node has no live agent session")
	}
	block := []string{node.Address, node.MeshAddress, remote}
	for _, i := range interfaces {
		if len(i.Addresses) >= nodepreflight.MaxAddresses {
			return nil, errors.New("an address list of the build node is full and may be truncated")
		}
		block = append(block, i.Addresses...)
	}
	return block, nil
}

// isolateCIRunner gives one job its own network and a holder whose egress block is confirmed
// in place. closeNetwork removes whatever was created and is safe to call after an error.
func isolateCIRunner(ctx context.Context, node docker.Runtime, name string, block []string, hold time.Duration) (holderID string, closeNetwork func(), err error) {
	cleanup := func(remove func(context.Context) error) {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ciRunnerCallTimeout)
		defer cancel()
		if err := remove(cctx); err != nil {
			slog.Warn("api: ci runner cleanup failed", slog.String("name", name), slog.String("error", err.Error()))
		}
	}
	closeNetwork = func() {
		if holderID != "" {
			cleanup(func(c context.Context) error { return node.Remove(c, holderID, true) })
		}
		cleanup(func(c context.Context) error { return node.RemoveNetwork(c, name) })
	}
	if _, err := node.EnsureNetwork(ctx, name); err != nil {
		return "", closeNetwork, fmt.Errorf("runner network: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, ciRunnerStartSlack)
	defer cancel()
	holderID, err = node.Create(ctx, ghrunner.EgressHolder(ghrunner.HolderName(name), name, block, hold))
	if err != nil {
		return holderID, closeNetwork, fmt.Errorf("create egress holder: %w", err)
	}
	if err := node.Start(ctx, holderID); err != nil {
		return holderID, closeNetwork, fmt.Errorf("start egress holder: %w", err)
	}
	ready, stop := context.WithTimeout(ctx, ciRunnerEgressBudget)
	defer stop()
	for {
		rc, err := node.Exec(ready, holderID, []string{"test", "-f", ghrunner.EgressReadyMarker})
		if err == nil {
			_, err = io.Copy(io.Discard, rc)
			_ = rc.Close()
		}
		if err == nil {
			return holderID, closeNetwork, nil
		}
		select {
		case <-ready.Done():
			return holderID, closeNetwork, fmt.Errorf("egress rules not confirmed: %w", err)
		case <-time.After(ciRunnerEgressPoll):
		}
	}
}

// deleteCIRunner removes the registration; a runner that took a job has already removed itself.
func (rt *Router) deleteCIRunner(ctx context.Context, client ciRunnerClient, instanceURL, owner, repo string, id int64) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ciRunnerCallTimeout)
	defer cancel()
	// A fresh token: the first one can expire before a long job ends.
	token, err := rt.ciRunnerToken(ctx, owner, repo)
	if err == nil {
		err = client.DeleteRunner(ctx, instanceURL, token, owner, repo, id)
	}
	if err != nil {
		rt.logger.Warn("api: ci runner registration not removed", slog.Int64("runner_id", id), slog.String("error", err.Error()))
	}
}

func (rt *Router) auditCIRunner(ctx context.Context, action string, job ghrunner.Job, detail map[string]any) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: ci runner audit id failed", slog.String("error", err.Error()))
		return
	}
	detail["repository"], detail["job_id"] = job.Repo, job.ID
	raw, err := json.Marshal(detail)
	if err != nil {
		rt.logger.Warn("api: ci runner audit detail failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorName: "ci-runners",
		Ability: AbilityRoot, Method: http.MethodPost, Path: githubHookPath, StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: action, Detail: string(raw),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: ci runner audit save failed", slog.String("error", err.Error()))
	}
}

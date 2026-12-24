package api

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/prcommand"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

type checkRerunner interface {
	RerunFromCheck(ctx context.Context, runID, actor, baseBranch string, p store.Pipeline) (store.PipelineRun, error)
}

type checkRerunStore interface {
	GetPipelineRunByCheck(ctx context.Context, app string, checkID int64) (store.PipelineRun, error)
	ListPipelineRunsForCommit(ctx context.Context, app, sha string, limit int) ([]store.PipelineRun, error)
	ListCheckedPipelineRunsForCommit(ctx context.Context, app, sha, trigger string, limit int) ([]store.PipelineRun, error)
	GetPipeline(ctx context.Context, id string) (store.Pipeline, error)
}

// checkDeliveryKey identifies a rerequest by its body, so a redelivery under a
// new delivery id is still seen. It is negative to stay clear of comment ids.
func checkDeliveryKey(body []byte) int64 {
	// ref: 26aa9f8c2d7a
	sum := sha256.Sum256(body)
	return -int64(binary.BigEndian.Uint64(sum[:8])>>1) - 1
}

// handleCheckWebhook runs after signature verification. A rerequest follows the
// same switch, permission lookup and rate limits as comment commands.
func (rt *Router) handleCheckWebhook(ctx context.Context, name string, gs store.GitSource, body []byte) (int, string) {
	ev, err := webhook.ParseCheckEvent(body)
	if err == nil && ev.Action != "rerequested" {
		return http.StatusOK, "ignored: not a check rerequest\n"
	}
	pc := rt.prCommands
	if pc == nil || pc.cfg.Disabled || !gs.PRCommentCommands {
		return http.StatusOK, "ignored: pull request comment commands are off\n"
	}
	if err != nil {
		return http.StatusBadRequest, "malformed payload"
	}
	asComment := webhook.IssueCommentEvent{CommentID: checkDeliveryKey(body), Commenter: ev.Sender, CommenterID: ev.SenderID, RepoFullName: ev.RepoFullName}
	if ev.SenderType == "Bot" || !githubLoginPattern.MatchString(ev.Sender) {
		return http.StatusOK, "ignored: unusable sender\n"
	}
	inst, token, owner, repo, ok := rt.githubTargetFor(ctx, name, gs)
	if !ok || !strings.EqualFold(ev.RepoFullName, owner+"/"+repo) {
		return http.StatusOK, "ignored: repository does not match\n"
	}
	first, err := rt.prCommentCommands.ClaimPRCommentCommand(ctx, name, asComment.CommentID, ev.Sender, string(prcommand.CIRerun), 0, pc.now(), pc.cfg.LogRetention)
	if err != nil {
		rt.logger.Error("api: check rerequest claim failed", slog.String("error", err.Error()), slog.String("app_name", name))
		return http.StatusInternalServerError, "internal error"
	}
	if !first {
		return http.StatusOK, "ignored: check rerequest already handled\n"
	}
	if ok, _ := pc.perUser.allow(prCommenterKey(inst, asComment)); !ok {
		rt.auditPRRefusalWindowed(ctx, pc, name, gs, asComment, prcommand.CIRerun, prRefusedRateLimitedUser)
		return http.StatusOK, "ignored: rate limited\n"
	}
	if ok, _ := pc.perPR.allow(name + "|check|" + ev.HeadSHA); !ok {
		rt.auditPRRefusalWindowed(ctx, pc, name, gs, asComment, prcommand.CIRerun, prRefusedRateLimitedPR)
		return http.StatusOK, "ignored: rate limited\n"
	}
	pc.run(func() {
		jctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pc.cfg.RunTimeout)
		defer cancel()
		if ok, why := rt.commenterCanWrite(jctx, inst, token, owner, repo, ev.Sender); !ok {
			rt.auditPRRefusalWindowed(jctx, pc, name, gs, asComment, prcommand.CIRerun, why)
			// A failed lookup decided nothing, so a redelivery may try again.
			if why == prRefusedPermissionLookup {
				if err := rt.prCommentCommands.ReleasePRCommentCommand(context.WithoutCancel(jctx), name, asComment.CommentID); err != nil {
					rt.logger.Error("api: check rerequest release failed", slog.String("error", err.Error()), slog.String("app_name", name))
				}
			}
			return
		}
		rt.rerunFromCheck(jctx, name, ev, asComment, inst, token, owner, repo)
	})
	return http.StatusAccepted, "check rerequest accepted\n"
}

// checkRerunTargets resolves a rerequest to runs: the run behind one check, or
// the newest pull request run with a check of each pipeline on the suite's commit.
func checkRerunTargets(ctx context.Context, st checkRerunStore, name string, ev webhook.CheckRerunEvent) ([]store.PipelineRun, error) {
	if ev.CheckRunID != 0 {
		r, err := st.GetPipelineRunByCheck(ctx, name, ev.CheckRunID)
		if err != nil || r.CommitSHA != ev.HeadSHA {
			return nil, err
		}
		return []store.PipelineRun{r}, nil
	}
	runs, err := st.ListCheckedPipelineRunsForCommit(ctx, name, ev.HeadSHA, pipeline.TriggerPullRequest, pipelineCommentRuns)
	seen := map[string]bool{}
	var out []store.PipelineRun
	for _, r := range runs {
		if !seen[r.PipelineID] {
			seen[r.PipelineID] = true
			out = append(out, r)
		}
	}
	return out, err
}

func (rt *Router) rerunFromCheck(ctx context.Context, name string, ev webhook.CheckRerunEvent, asComment webhook.IssueCommentEvent, inst, token, owner, repo string) {
	log := rt.logger.With(slog.String("app_name", name), slog.String("actor", ev.Sender))
	refuse := func(reason, note string) {
		log.Info("api: check rerequest refused", slog.String("reason", reason), slog.String("note", note))
		rt.auditPRCommandRefused(ctx, name, asComment, prcommand.CIRerun, reason, note, 0)
	}
	st, ok := rt.pipelineStore.(checkRerunStore)
	rerunner, can := rt.pipelineRunner.(checkRerunner)
	if !ok || !can {
		refuse(prRefusedBlocked, "pipelines are not available")
		return
	}
	if frozen, reason := rt.freezeStatus(ctx, name); frozen {
		refuse(prRefusedBlocked, "deploys are frozen "+reason)
		return
	}
	runs, err := checkRerunTargets(ctx, st, name, ev)
	if err != nil || len(runs) == 0 {
		refuse(prRefusedBlocked, "no pipeline run matches this check")
		return
	}
	for _, r := range runs {
		if r.TriggerKind != pipeline.TriggerPullRequest || r.PRNumber <= 0 {
			refuse(prRefusedBlocked, "only pull request runs can be rerun from a check")
			continue
		}
		if r.Isolation == store.PipelineIsolationFork {
			refuse(prRefusedFork, "")
			continue
		}
		if r.HoldState != "" {
			refuse(prRefusedBlocked, "the run is held or was rejected")
			continue
		}
		p, err := st.GetPipeline(ctx, r.PipelineID)
		if err != nil || p.AppName != name || !p.Enabled {
			refuse(prRefusedBlocked, "the pipeline is gone or disabled")
			continue
		}
		pr, err := rt.githubAppClient.GetPullRequest(ctx, inst, token, owner, repo, r.PRNumber)
		if err != nil {
			refuse(prRefusedPRLookup, "")
			continue
		}
		if pr.State != "open" || pr.Merged {
			refuse(prRefusedPRNotOpen, "")
			continue
		}
		if !strings.EqualFold(pr.BaseRepoFullName, owner+"/"+repo) {
			refuse(prRefusedRepoMismatch, "")
			continue
		}
		// A fork's code must never run under a level recorded as same-repository.
		if !strings.EqualFold(pr.HeadRepoFullName, pr.BaseRepoFullName) {
			refuse(prRefusedFork, "")
			continue
		}
		next, busy, err := rt.startCheckRerun(ctx, st, rerunner, name, prCommentActorTmpl+ev.Sender, pr.BaseRef, r, p)
		if busy {
			refuse(prRefusedBlocked, "this pipeline is already running for the commit")
			continue
		}
		if err != nil {
			log.Warn("api: check rerequest: rerun failed", slog.String("run_id", r.ID), slog.String("error", err.Error()))
			refuse(prRefusedBlocked, "the run could not be started")
			continue
		}
		rt.recordCheckRerunEvent(ctx, name, ev.Sender, fmt.Sprintf("run #%d repeats run #%d", next.Number, r.Number))
	}
}

// startCheckRerun checks for an unfinished run and starts the rerun under one
// lock, so two rerequests cannot both pass the check.
func (rt *Router) startCheckRerun(ctx context.Context, st checkRerunStore, rerunner checkRerunner, name, actor, base string, r store.PipelineRun, p store.Pipeline) (store.PipelineRun, bool, error) {
	locks := &rt.prCommands.checkLocks
	sum := sha256.Sum256([]byte(name + "|" + r.PipelineID + "|" + r.CommitSHA))
	mu := &locks[int(sum[0])%len(locks)]
	mu.Lock()
	defer mu.Unlock()
	latest, err := st.ListPipelineRunsForCommit(ctx, name, r.CommitSHA, pipelineCommentRuns)
	if err != nil {
		return store.PipelineRun{}, false, fmt.Errorf("api: load run history: %w", err)
	}
	for _, l := range latest {
		if l.PipelineID == r.PipelineID && !store.IsPipelineTerminal(l.Status) {
			return store.PipelineRun{}, true, nil
		}
	}
	next, err := rerunner.RerunFromCheck(ctx, r.ID, actor, base, p)
	return next, false, err
}

func (rt *Router) recordCheckRerunEvent(ctx context.Context, name, login, detail string) {
	s := rt.appEvents()
	if s == nil {
		return
	}
	e := store.AppEvent{AppName: name, Kind: appEventPRCommand, Actor: prCommentActorTmpl + login, Title: "Check rerun requested", Detail: detail}
	if err := s.AddAppEvent(ctx, e); err != nil {
		rt.logger.Error("api: record check rerun event failed", slog.String("error", err.Error()), slog.String("app_name", name))
	}
}

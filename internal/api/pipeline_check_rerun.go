package api

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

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
	GetPipeline(ctx context.Context, id string) (store.Pipeline, error)
}

// checkDeliveryKey identifies a rerequest by its body, so a redelivery under a
// new delivery id is still seen. It is negative to stay clear of comment ids.
func checkDeliveryKey(body []byte) int64 {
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
	asComment := webhook.IssueCommentEvent{CommentID: checkDeliveryKey(body), Commenter: ev.Sender, RepoFullName: ev.RepoFullName}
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
	if ok, _ := pc.perUser.allow(strings.ToLower(ev.Sender)); !ok {
		rt.auditPRRefusalWindowed(ctx, pc, name, asComment, prcommand.CIRerun, prRefusedRateLimitedUser)
		return http.StatusOK, "ignored: rate limited\n"
	}
	if ok, _ := pc.perPR.allow(name + "|check|" + ev.HeadSHA); !ok {
		rt.auditPRRefusalWindowed(ctx, pc, name, asComment, prcommand.CIRerun, prRefusedRateLimitedPR)
		return http.StatusOK, "ignored: rate limited\n"
	}
	pc.run(func() {
		jctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pc.cfg.RunTimeout)
		defer cancel()
		if ok, why := rt.commenterCanWrite(jctx, inst, token, owner, repo, ev.Sender); !ok {
			rt.auditPRRefusalWindowed(jctx, pc, name, asComment, prcommand.CIRerun, why)
			return
		}
		rt.rerunFromCheck(jctx, name, gs, ev, asComment, inst, token, owner, repo)
	})
	return http.StatusAccepted, "check rerequest accepted\n"
}

// checkRerunTargets resolves a rerequest to runs: the run behind one check, or
// the newest run of each pipeline on the suite's commit.
func checkRerunTargets(ctx context.Context, st checkRerunStore, name string, ev webhook.CheckRerunEvent) ([]store.PipelineRun, error) {
	if ev.CheckRunID != 0 {
		r, err := st.GetPipelineRunByCheck(ctx, name, ev.CheckRunID)
		if err != nil || r.CommitSHA != ev.HeadSHA {
			return nil, err
		}
		return []store.PipelineRun{r}, nil
	}
	runs, err := st.ListPipelineRunsForCommit(ctx, name, ev.HeadSHA, pipelineCommentRuns)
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

func (rt *Router) rerunFromCheck(ctx context.Context, name string, gs store.GitSource, ev webhook.CheckRerunEvent, asComment webhook.IssueCommentEvent, inst, token, owner, repo string) {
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
	latest, err := st.ListPipelineRunsForCommit(ctx, name, ev.HeadSHA, pipelineCommentRuns)
	if err != nil {
		refuse(prRefusedBlocked, "run history could not be loaded")
		return
	}
	busy := map[string]bool{}
	for _, r := range latest {
		busy[r.PipelineID] = busy[r.PipelineID] || !store.IsPipelineTerminal(r.Status)
	}
	for _, r := range runs {
		if busy[r.PipelineID] {
			refuse(prRefusedBlocked, "this pipeline is already running for the commit")
			continue
		}
		p, err := st.GetPipeline(ctx, r.PipelineID)
		if err != nil || p.AppName != name || !p.Enabled {
			refuse(prRefusedBlocked, "the pipeline is gone or disabled")
			continue
		}
		base := gitSourceBranch(gs)
		if r.PRNumber > 0 {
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
			fork := !strings.EqualFold(pr.HeadRepoFullName, pr.BaseRepoFullName)
			// A fork's code must never run under a level recorded as same-repository.
			if (fork || r.Isolation == store.PipelineIsolationFork) && (!gs.PRCommentCommandsForks || r.Isolation != store.PipelineIsolationFork) {
				refuse(prRefusedFork, "")
				continue
			}
			base = pr.BaseRef
		} else if r.Isolation == store.PipelineIsolationFork {
			refuse(prRefusedFork, "")
			continue
		}
		next, err := rerunner.RerunFromCheck(ctx, r.ID, prCommentActorTmpl+ev.Sender, base, p)
		if err != nil {
			log.Warn("api: check rerequest: rerun failed", slog.String("run_id", r.ID), slog.String("error", err.Error()))
			refuse(prRefusedBlocked, "the run could not be started")
			continue
		}
		rt.recordCheckRerunEvent(ctx, name, ev.Sender, fmt.Sprintf("run #%d repeats run #%d", next.Number, r.Number))
	}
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

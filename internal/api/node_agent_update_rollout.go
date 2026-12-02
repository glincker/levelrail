package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/nodeinsight"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

// rolloutMu keeps two agent checks from both auto pausing and alerting.
var rolloutMu sync.Mutex

// rolloutInputs reads the wave settings and the fleet. The fleet is nil when
// there is nothing to stage.
func (rt *Router) rolloutInputs(ctx context.Context) (nodeinsight.WaveOptions, []nodeinsight.WaveNode) {
	rs := rt.runtimeSettings
	nodes, err := rt.nodes.ListNodes(ctx)
	if rs == nil || err != nil {
		return nodeinsight.WaveOptions{}, nil
	}
	in := make([]nodeinsight.WaveNode, 0, len(nodes))
	for i := range nodes {
		v := nodes[i].AgentVersion
		if rt.isLocalNodeRecord(&nodes[i]) {
			v = version.Version
		}
		snap := rt.agentVersions.Snapshot(nodes[i].ID)
		in = append(in, nodeinsight.WaveNode{
			ID: nodes[i].ID, Online: nodes[i].Status == store.NodeStatusOnline, Version: v,
			RolledBackFrom: snap.RolledBackFrom, Since: snap.Since,
		})
	}
	return nodeinsight.WaveOptions{
		Size:    nodeinsight.EffectiveWaveSize(rs.Int(ctx, runtimesettings.KeyAgentUpdateWaveSize), rs.Int(ctx, runtimesettings.KeyAgentUpdateWavePercent), len(in)),
		Waves:   rs.Int(ctx, runtimesettings.KeyAgentUpdateWaveCount),
		Soak:    time.Duration(rs.Int(ctx, runtimesettings.KeyAgentUpdateWaveSoak)) * time.Second,
		Now:     time.Now(),
		Control: nodeinsight.ParseRolloutControl(rs.String(ctx, runtimesettings.KeyAgentUpdateRollout)),
	}, in
}

// waveWait holds a node until the waves before it are healthy on the target.
// A wave node rolling back pauses the whole rollout, with an audit entry and an alert.
func (rt *Router) waveWait(ctx context.Context, n *store.Node, target string) string {
	if rt.runtimeSettings == nil {
		return ""
	}
	o, in := rt.rolloutInputs(ctx)
	if in == nil {
		return ""
	}
	d := nodeinsight.WaveCheckWith(n.ID, o, in, target)
	if d.Halted && !d.Paused {
		rt.autoPauseRollout(ctx, target, d)
	}
	return d.Wait
}

func (rt *Router) autoPauseRollout(ctx context.Context, target string, d nodeinsight.WaveDecision) {
	rolloutMu.Lock()
	defer rolloutMu.Unlock()
	cur := nodeinsight.ParseRolloutControl(rt.runtimeSettings.String(ctx, runtimesettings.KeyAgentUpdateRollout)).For(target)
	if cur.State != "" {
		return
	}
	c := nodeinsight.RolloutControl{State: nodeinsight.RolloutPaused, Target: target, Node: d.FailedNode, Reason: d.Wait, By: "system", At: time.Now()}
	if err := rt.saveRolloutControl(ctx, c); err != nil {
		rt.logger.Warn("api: agent update rollout save failed", slog.String("error", err.Error()))
		return
	}
	rt.auditRollout(ctx, "system", "agent-update", "agent update rollout", http.MethodPost, "/api/v1/agent-update/rollout/pause")
	rt.notifyRolloutPaused(fmt.Sprintf("Agent update to %s is paused: %s. Fix the node, then resume with: %s nodes agent-update rollout resume", target, d.Wait, rt.cliName()))
}

func (rt *Router) saveRolloutControl(ctx context.Context, c nodeinsight.RolloutControl) error {
	raw, err := json.Marshal(c.Encode())
	if err == nil {
		_, err = rt.runtimeSettings.Set(ctx, runtimesettings.KeyAgentUpdateRollout, raw, "agent-update")
	}
	if err != nil {
		return fmt.Errorf("save rollout control: %w", err)
	}
	return nil
}

// rolloutStatus is the staged rollout state for the control plane version.
func (rt *Router) rolloutStatus(ctx context.Context) nodeinsight.Rollout {
	o, in := rt.rolloutInputs(ctx)
	return nodeinsight.BuildRollout(o, in, version.Version)
}

func (rt *Router) handleAgentUpdateRollout(w http.ResponseWriter, r *http.Request) {
	if rt.runtimeSettings == nil {
		writeError(w, http.StatusServiceUnavailable, "runtime settings are not available")
		return
	}
	writeJSON(w, http.StatusOK, rt.rolloutStatus(r.Context()))
}

// handleAgentUpdateRolloutControl serves pause, resume and abort for the
// current target. A rollout that is already in that state answers 409.
func (rt *Router) handleAgentUpdateRolloutControl(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if rt.runtimeSettings == nil {
			writeError(w, http.StatusServiceUnavailable, "runtime settings are not available")
			return
		}
		rolloutMu.Lock()
		cur := nodeinsight.ParseRolloutControl(rt.runtimeSettings.String(r.Context(), runtimesettings.KeyAgentUpdateRollout))
		next, ok := cur.Transition(action, version.Version, rt.accessActor(r).name, time.Now())
		var saveErr error
		if ok {
			saveErr = rt.saveRolloutControl(r.Context(), next)
		}
		rolloutMu.Unlock()
		if saveErr != nil {
			rt.internalError(w, "api: agent update rollout save failed", saveErr)
			return
		}
		if !ok {
			writeError(w, http.StatusConflict, "the rollout is already "+cur.For(version.Version).State+" or has nothing to "+action)
			return
		}
		rt.auditRollout(r.Context(), rt.accessActor(r).kind, rt.accessActor(r).id, rt.accessActor(r).name, r.Method, "/api/v1/agent-update/rollout/"+action)
		writeJSON(w, http.StatusOK, rt.rolloutStatus(r.Context()))
	}
}

func (rt *Router) auditRollout(ctx context.Context, actorType, actorID, actorName, method, path string) {
	if rt.auditLog == nil {
		return
	}
	entryID, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	entry := store.AuditEntry{
		ID: entryID, ActorType: actorType, ActorID: actorID, ActorName: actorName,
		Ability: AbilityRoot, Method: method, StatusCode: http.StatusOK, Path: path,
		CreatedAt: store.FormatAuditTime(time.Now()),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: agent update rollout audit failed", slog.String("error", err.Error()))
	}
}

// notifyRolloutPaused sends text to every enabled instance wide channel.
func (rt *Router) notifyRolloutPaused(text string) {
	if rt.deviceNotifier == nil || rt.notificationChannels == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), deviceNoticeTimeout)
		defer cancel()
		channels, err := rt.notificationChannels.ListNotificationChannels(ctx)
		if err != nil {
			rt.logger.Error("api: list notification channels for rollout pause failed", slog.String("error", err.Error()))
			return
		}
		for _, c := range channels {
			if !c.Enabled || c.ProjectID != "" {
				continue
			}
			if err := rt.deviceNotifier.SendNotice(alerting.WithPushAudience(ctx, alerting.PushAudience{RootOnly: true}), c, text); err != nil {
				rt.logger.Error("api: send rollout pause notice failed", slog.String("channel_id", c.ID), slog.String("error", err.Error()))
			}
		}
	}()
}

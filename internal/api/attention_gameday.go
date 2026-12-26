package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/gameday"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	kindRecoveryRehearsal = "backup_recovery_rehearsal"
	linkRecoveryRehearsal = "/settings/control-plane-backup"
)

// rehearsalAttentionItems raises one item when the last recovery rehearsal failed, missed a target or is out of date.
// Only an instance admin can start one, so only they are told. Never run and no off-box backups stay quiet: the doctor covers those.
func (rt *Router) rehearsalAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: e61875ba8972
	if rt.cpDR == nil || rt.demo != nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	rep := rt.latestGameDay(r.Context())
	if rep == nil {
		return nil
	}
	maxAge := 0
	if rt.runtimeSettings != nil {
		maxAge = rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyCPDRRehearsalMaxAge)
	}
	it, ok := rehearsalItem(rep, maxAge, now)
	if !ok {
		return nil
	}
	st, err := rt.cpDR.Status(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: disaster recovery status failed", slog.String("error", err.Error()))
		return nil
	}
	if !st.Configured {
		return nil
	}
	return []attention.Item{it}
}

func rehearsalItem(rep *gameday.Report, maxAgeDays int, now time.Time) (attention.Item, bool) {
	const subject = "control-plane"
	build := func(severity, class, state, title, detail, action string) attention.Item {
		it := feedItem(severity, kindRecoveryRehearsal, subject, detail, map[string]string{"state": state, "run": rep.ID})
		it.Title, it.Action, it.Link, it.Class = title, action, linkRecoveryRehearsal, class
		return it
	}
	missedRTO, missedRPO := rep.RTOMet != nil && !*rep.RTOMet, rep.RPOMet != nil && !*rep.RPOMet
	const fixAction = "Open Disaster recovery, fix the failed step and run the rehearsal again"
	switch {
	case rep.State == gameday.StateFailed:
		return build(attention.Warning, attention.ClassIncident, "failed", "The last recovery rehearsal failed",
			fmt.Sprintf("%d of %d steps failed, so a recovery of this server is not proven", rep.Failures, len(rep.Steps)), fixAction), true
	case missedRTO || missedRPO:
		what := "the recovery time and data loss targets"
		if !missedRPO {
			what = "the recovery time target"
		} else if !missedRTO {
			what = "the data loss target"
		}
		return build(attention.Warning, attention.ClassIncident, "over_target", "The last recovery rehearsal missed a target",
			"Every step passed, but the run missed "+what, "Open Disaster recovery and compare the measured times with the targets"), true
	case maxAgeDays > 0 && now.Sub(rep.FinishedAt) > time.Duration(maxAgeDays)*24*time.Hour:
		return build(attention.Info, attention.ClassRecommendation, "stale", "The last recovery rehearsal is out of date",
			fmt.Sprintf("The last rehearsal finished %d days ago, the reminder is set to %d days", int(now.Sub(rep.FinishedAt).Hours()/24), maxAgeDays), "Open Disaster recovery and run a rehearsal"), true
	}
	return attention.Item{}, false
}

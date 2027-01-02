package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func (rt *Router) noticeChannelIDs(ctx context.Context, key string) []string {
	// ref: 6d7f094a7e78
	if rt.runtimeSettings == nil {
		return nil
	}
	return attentionChannelIDs(rt.runtimeSettings.String(ctx, key))
}

func (rt *Router) sendNoticeChannels(ctx context.Context, ids []string, text string) (int, string) {
	failure, accepted := rt.sendServerWideChannels(ctx, ids, text)
	return accepted, failure
}

// ReleaseNotice announces new releases to the channels in updates.release_notify_channels.
func (rt *Router) ReleaseNotice(marks alerting.NoticeMarks) *alerting.PlatformRelease {
	return &alerting.PlatformRelease{Marks: marks, Send: rt.sendNoticeChannels, Channels: func(ctx context.Context) []string {
		return rt.noticeChannelIDs(ctx, runtimesettings.KeyReleaseNotifyChannels)
	}}
}

// RunOutageNotices tells the chosen channels after a reboot or restart, until ctx ends. It returns at once.
func (rt *Router) RunOutageNotices(ctx context.Context, marks alerting.NoticeMarks) {
	if rt.outages == nil || rt.runtimeSettings == nil {
		return
	}
	wait := func(ctx context.Context) time.Duration {
		return max(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyOutageInterval), time.Second)
	}
	footprint.AfterVar(ctx, 0, wait, func(ctx context.Context) {
		if err := rt.notifyOutage(ctx, marks, time.Now()); err != nil && ctx.Err() == nil {
			rt.logger.Warn("api: outage notice failed", slog.String("error", err.Error()))
		}
	})
}

func (rt *Router) notifyOutage(ctx context.Context, marks alerting.NoticeMarks, now time.Time) error {
	ids := rt.noticeChannelIDs(ctx, runtimesettings.KeyOutageNotifyChannels)
	if len(ids) == 0 {
		return nil
	}
	list, err := rt.outages.Store.ListOutages(ctx)
	if err != nil {
		return err
	}
	n := alerting.OutageNotice{Marks: marks, Send: rt.sendNoticeChannels, ChannelIDs: ids,
		Settle: rt.runtimeSettings.Duration(ctx, runtimesettings.KeyOutageNotifySettle)}
	o, due := alerting.DueOutage(list, n.Settle, now)
	if !due {
		return nil
	}
	var before []string
	if err := json.Unmarshal([]byte(o.RunningBefore), &before); err != nil {
		rt.logger.Warn("api: outage notice: unreadable app list", slog.String("error", err.Error()))
	}
	running, err := rt.outageRunningApps(ctx)
	if err != nil {
		return err
	}
	notBack := slices.DeleteFunc(before, func(app string) bool { return slices.Contains(running, app) })
	return n.Notify(ctx, o, notBack)
}

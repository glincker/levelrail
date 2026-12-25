package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// chatGrantsWithout splits the chat.command_apps entries, reporting whether app had any.
func (rt *Router) chatGrantsWithout(ctx context.Context, app string) (kept []string, had bool, err error) {
	// ref: d529662b6ca8
	entries, err := rt.runtimeSettings.ListChecked(ctx, runtimesettings.KeyChatCommandApps)
	if err != nil {
		return nil, false, err
	}
	kept = slices.DeleteFunc(slices.Clone(entries), func(e string) bool {
		_, _, name, ok := runtimesettings.SplitChatCommandAppEntry(e)
		return ok && name == app
	})
	return kept, len(kept) != len(entries), nil
}

func (rt *Router) hasAppChatGrants(ctx context.Context, app string) bool {
	_, had, err := rt.chatGrantsWithout(ctx, app)
	return err == nil && had
}

// forgetAppChatGrants drops a deleted app's grants, so a later app of the same name is not exposed.
func (rt *Router) forgetAppChatGrants(ctx context.Context, app string) {
	settingWriteMu.Lock()
	defer settingWriteMu.Unlock()
	kept, had, err := rt.chatGrantsWithout(ctx, app)
	if err == nil && had {
		var raw []byte
		if raw, err = json.Marshal(kept); err == nil {
			_, err = rt.runtimeSettings.Set(ctx, runtimesettings.KeyChatCommandApps, raw, "app-delete")
		}
	}
	if err != nil {
		rt.logger.Warn("api: delete app: drop chat command grants failed", slog.String("error", err.Error()), slog.String("name", app))
	}
}

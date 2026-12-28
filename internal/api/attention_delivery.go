package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

type attentionDeliveryResource struct {
	Enabled     bool     `json:"enabled"`
	MinSeverity string   `json:"min_severity"`
	ChannelIDs  []string `json:"channel_ids"`
	Push        bool     `json:"push"`
	HoldMinutes int      `json:"hold_minutes"`
	HourlyCap   int      `json:"hourly_cap"`
}

type attentionDeliveryRequest struct {
	Enabled     *bool     `json:"enabled"`
	MinSeverity *string   `json:"min_severity"`
	ChannelIDs  *[]string `json:"channel_ids"`
	Push        *bool     `json:"push"`
	HoldMinutes *int      `json:"hold_minutes"`
	HourlyCap   *int      `json:"hourly_cap"`
}

// handleGetAttentionDelivery returns how attention items are sent to notification channels.
func (rt *Router) handleGetAttentionDelivery(w http.ResponseWriter, r *http.Request) {
	// ref: de1b1646660d
	if rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "runtime settings are not configured")
		return
	}
	writeJSON(w, http.StatusOK, rt.attentionDeliveryResource(r))
}

func (rt *Router) attentionDeliveryResource(r *http.Request) attentionDeliveryResource {
	ctx, rs := r.Context(), rt.runtimeSettings
	ids := attentionChannelIDs(rs.String(ctx, runtimesettings.KeyAttentionNotifyChannels))
	if ids == nil {
		ids = []string{}
	}
	return attentionDeliveryResource{
		Enabled:     rs.Bool(ctx, runtimesettings.KeyAttentionNotifyEnabled),
		MinSeverity: rs.String(ctx, runtimesettings.KeyAttentionNotifyMinimum),
		ChannelIDs:  ids,
		Push:        rs.Bool(ctx, runtimesettings.KeyAttentionNotifyPush),
		HoldMinutes: rs.Limit(ctx, runtimesettings.KeyAttentionClearHold),
		HourlyCap:   rs.Limit(ctx, runtimesettings.KeyAttentionHourlyCap),
	}
}

// handlePutAttentionDelivery changes how attention items are sent. Omitted fields keep their value.
func (rt *Router) handlePutAttentionDelivery(w http.ResponseWriter, r *http.Request) {
	if rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "runtime settings are not configured")
		return
	}
	req, ok := decodeJSON[attentionDeliveryRequest](w, r, 1<<14, decodeMessage("body must be JSON with any of enabled, min_severity, channel_ids, push, hold_minutes, hourly_cap"))
	if !ok {
		return
	}
	if req.ChannelIDs != nil && !rt.checkAttentionChannels(w, r, *req.ChannelIDs) {
		return
	}
	changes := map[string]any{}
	if req.Enabled != nil {
		changes[runtimesettings.KeyAttentionNotifyEnabled] = *req.Enabled
	}
	if req.MinSeverity != nil {
		changes[runtimesettings.KeyAttentionNotifyMinimum] = *req.MinSeverity
	}
	if req.ChannelIDs != nil {
		changes[runtimesettings.KeyAttentionNotifyChannels] = strings.Join(*req.ChannelIDs, ",")
	}
	if req.Push != nil {
		changes[runtimesettings.KeyAttentionNotifyPush] = *req.Push
	}
	if req.HoldMinutes != nil {
		changes[runtimesettings.KeyAttentionClearHold] = json.Number(strconv.Itoa(*req.HoldMinutes))
	}
	if req.HourlyCap != nil {
		changes[runtimesettings.KeyAttentionHourlyCap] = json.Number(strconv.Itoa(*req.HourlyCap))
	}
	actor := rt.eventActor(r)
	for key, value := range changes {
		raw, err := json.Marshal(value)
		if err != nil {
			rt.internalError(w, "api: put attention delivery: encode", err)
			return
		}
		if _, err := rt.runtimeSettings.Set(r.Context(), key, raw, actor); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, rt.attentionDeliveryResource(r))
}

// checkAttentionChannels accepts only existing server wide channels.
func (rt *Router) checkAttentionChannels(w http.ResponseWriter, r *http.Request, ids []string) bool {
	if len(ids) == 0 {
		return true
	}
	if rt.notificationChannels == nil {
		writeError(w, http.StatusNotImplemented, "notification channels are not configured")
		return false
	}
	channels, err := rt.notificationChannels.ListNotificationChannels(r.Context())
	if err != nil {
		rt.internalError(w, "api: put attention delivery: list channels", err)
		return false
	}
	known := []string{}
	for _, c := range channels {
		if c.ProjectID == "" {
			known = append(known, c.ID)
		}
	}
	for _, id := range ids {
		if !slices.Contains(known, id) {
			writeError(w, http.StatusBadRequest, "channel "+strconv.Quote(id)+" is not a server wide notification channel")
			return false
		}
	}
	return true
}

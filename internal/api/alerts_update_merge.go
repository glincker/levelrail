package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/alerting"
)

// decodeAlertRuleUpdate reads the PUT body, keeping stored values for unsent fields when asked to.
// Opt in, because a plain PUT replaces the rule and callers rely on omission to clear.
func decodeAlertRuleUpdate(w http.ResponseWriter, r *http.Request, prev alerting.Rule) (ruleResource, bool) {
	// ref: 41c5b839cf19
	var req ruleResource
	if r.URL.Query().Get(queryKeepUnset) != "true" {
		return req, decodeReq(w, r, &req)
	}
	var raw json.RawMessage
	if !decodeReq(w, r, &raw) {
		return req, false
	}
	req, err := mergeAlertRule(prev, raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, msgInvalidRequestBody)
		return req, false
	}
	return req, true
}

// mergeAlertRule lays the sent fields over the stored rule, for PUT ?keep_unset=true.
func mergeAlertRule(prev alerting.Rule, body []byte) (ruleResource, error) {
	var out ruleResource
	var sent map[string]any
	if err := json.Unmarshal(body, &sent); err != nil {
		return out, err
	}
	base := toRuleResource(prev)
	// An unsent enabled keeps the rule's own flag, not the one a paused channel masks.
	base.Enabled = prev.OwnEnabled
	// A channel rule's notify fields are resolved from the channel on read; saving them would copy its secret onto the rule.
	if prev.ChannelID != "" {
		base.NotifyURL, base.NotifyKind = "", ""
	}
	if id, ok := sent["channel_id"].(string); ok && id != "" {
		base.NotifyURL, base.NotifyKind = "", ""
	} else if url, _ := sent["notify_url"].(string); url != "" {
		if _, has := sent["channel_id"]; !has {
			base.ChannelID = ""
		}
	}
	raw, err := json.Marshal(base)
	if err != nil {
		return out, fmt.Errorf("encode stored rule: %w", err)
	}
	merged := map[string]any{}
	if err := json.Unmarshal(raw, &merged); err != nil {
		return out, fmt.Errorf("decode stored rule: %w", err)
	}
	for k, v := range sent {
		if k == "slo" {
			v = mergeSLOFields(merged[k], v)
		}
		merged[k] = v
	}
	if raw, err = json.Marshal(merged); err != nil {
		return out, fmt.Errorf("encode merged rule: %w", err)
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}

// mergeSLOFields keeps the SLO parts the caller left out; an availability objective drops the old latency.
func mergeSLOFields(prev, next any) any {
	old, okOld := prev.(map[string]any)
	upd, okNew := next.(map[string]any)
	if !okOld || !okNew {
		return next
	}
	if upd["objective"] == alerting.SLOAvailability {
		delete(old, "latency_ms")
	}
	for k, v := range upd {
		old[k] = v
	}
	return old
}

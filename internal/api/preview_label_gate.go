package api

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const maxPreviewLabelLen = 100

// previewLabelGateMessage is the single-label form of previewLabelsGateMessage.
func previewLabelGateMessage(label string, ev webhook.PullRequestEvent) string {
	if label == "" {
		return previewLabelsGateMessage(nil, ev)
	}
	return previewLabelsGateMessage([]string{label}, ev)
}

// previewLabelsGateMessage returns why a pull request event is skipped by the
// label gate (any of labels), or "" to go ahead. Providers whose payload has no labels are never gated.
func previewLabelsGateMessage(labels []string, ev webhook.PullRequestEvent) string {
	if len(labels) == 0 {
		if ev.LabelAdded != "" {
			return fmt.Sprintf("ignored: pull request #%d was labeled and no label gate is set\n", ev.Number)
		}
		return ""
	}
	if !ev.LabelsKnown {
		return ""
	}
	// A "labeled" delivery only counts when it added a gate label, so other labels do not redeploy.
	if ev.LabelAdded != "" && !containsFold(labels, ev.LabelAdded) {
		return fmt.Sprintf("ignored: label %q is not a preview label (%s)\n", ev.LabelAdded, strings.Join(labels, ", "))
	}
	for _, l := range labels {
		if ev.HasLabel(l) {
			return ""
		}
	}
	return fmt.Sprintf("ignored: pull request #%d has none of the preview labels (%s), previews build once one is added\n", ev.Number, strings.Join(labels, ", "))
}

// previewEffectiveLabels folds the legacy single label into the any-of list.
func previewEffectiveLabels(s store.PreviewAppSettings) []string {
	out := append([]string{}, s.RequireLabels...)
	if s.RequireLabel != "" && !containsFold(out, s.RequireLabel) {
		out = append(out, s.RequireLabel)
	}
	return out
}

// applyPreviewLabelField validates the label gate of a policy update.
func applyPreviewLabelField(s *store.PreviewAppSettings, req setPreviewPolicyRequest) string {
	if req.RequireLabel == nil {
		return ""
	}
	label := strings.TrimSpace(*req.RequireLabel)
	if len(label) > maxPreviewLabelLen {
		return fmt.Sprintf("require_label must be at most %d characters", maxPreviewLabelLen)
	}
	if strings.IndexFunc(label, unicode.IsControl) >= 0 {
		return "require_label must not contain control characters"
	}
	s.RequireLabel = label
	return ""
}

package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

func TestPreviewLabelGateMessage(t *testing.T) {
	base := webhook.PullRequestEvent{Number: 7, LabelsKnown: true, Labels: []string{"Preview"}}
	if m := previewLabelGateMessage("", base); m != "" {
		t.Fatalf("no gate must pass, got %q", m)
	}
	if m := previewLabelGateMessage("preview", base); m != "" {
		t.Fatalf("label present must pass, got %q", m)
	}
	none := webhook.PullRequestEvent{Number: 7, LabelsKnown: true}
	if m := previewLabelGateMessage("preview", none); m == "" {
		t.Fatal("missing label must be gated")
	}
	other := webhook.PullRequestEvent{Number: 7, LabelsKnown: true, Labels: []string{"preview", "bug"}, LabelAdded: "bug"}
	if m := previewLabelGateMessage("preview", other); m == "" {
		t.Fatal("another label being added must not redeploy")
	}
	added := webhook.PullRequestEvent{Number: 7, LabelsKnown: true, Labels: []string{"preview"}, LabelAdded: "preview"}
	if m := previewLabelGateMessage("preview", added); m != "" {
		t.Fatalf("adding the gate label must pass, got %q", m)
	}
	if m := previewLabelGateMessage("", added); m == "" {
		t.Fatal("a labeled delivery with no gate must be ignored")
	}
	if m := previewLabelGateMessage("preview", webhook.PullRequestEvent{Number: 7}); m != "" {
		t.Fatalf("providers without labels are never gated, got %q", m)
	}
}

func TestApplyPreviewLabelField(t *testing.T) {
	var s store.PreviewAppSettings
	l := "  preview "
	if msg := applyPreviewLabelField(&s, setPreviewPolicyRequest{RequireLabel: &l}); msg != "" || s.RequireLabel != "preview" {
		t.Fatalf("msg=%q val=%q", msg, s.RequireLabel)
	}
	bad := "a\nb"
	if msg := applyPreviewLabelField(&s, setPreviewPolicyRequest{RequireLabel: &bad}); msg == "" {
		t.Fatal("control characters must be rejected")
	}
	empty := ""
	if msg := applyPreviewLabelField(&s, setPreviewPolicyRequest{RequireLabel: &empty}); msg != "" || s.RequireLabel != "" {
		t.Fatalf("empty must clear, msg=%q", msg)
	}
}

func TestPreviewBranchFiltersAndLabels(t *testing.T) {
	ev := webhook.PullRequestEvent{Number: 3, BaseRef: "release/1.2", HeadRef: "feat/login", LabelsKnown: true, Labels: []string{"Deploy"}}
	s := store.PreviewAppSettings{}
	if m := previewBranchFilterMessage(s, "main", ev); m == "" {
		t.Fatal("no target filter must keep the tracked branch only")
	}
	s.TargetBranches = []string{"main", "release/*"}
	if m := previewBranchFilterMessage(s, "main", ev); m != "" {
		t.Fatalf("target glob must match, got %q", m)
	}
	s.HeadInclude = []string{"fix/*"}
	if m := previewBranchFilterMessage(s, "main", ev); m == "" {
		t.Fatal("head include miss must be filtered")
	}
	s.HeadInclude = []string{"feat/*"}
	s.HeadExclude = []string{"feat/lo*"}
	if m := previewBranchFilterMessage(s, "main", ev); m == "" {
		t.Fatal("head exclude must win over include")
	}
	if m := previewLabelsGateMessage([]string{"preview", "deploy"}, ev); m != "" {
		t.Fatalf("any of the labels must pass, got %q", m)
	}
	if m := previewLabelsGateMessage([]string{"preview", "qa"}, ev); m == "" {
		t.Fatal("none of the labels must be gated")
	}
	legacy := store.PreviewAppSettings{RequireLabel: "preview", RequireLabels: []string{"deploy"}}
	if got := previewEffectiveLabels(legacy); len(got) != 2 {
		t.Fatalf("legacy label must fold in, got %v", got)
	}
}

func TestApplyPreviewTriggerFieldsRejectsBadGlob(t *testing.T) {
	var s store.PreviewAppSettings
	bad := []string{"feat/[", "ok"}
	msg := applyPreviewTriggerFields(&s, setPreviewPolicyRequest{HeadInclude: &bad})
	if msg == "" || !strings.Contains(msg, "feat/[") {
		t.Fatalf("bad pattern must be named, got %q", msg)
	}
	good := []string{" main ", "", "release/*"}
	if msg := applyPreviewTriggerFields(&s, setPreviewPolicyRequest{TargetBranches: &good}); msg != "" || len(s.TargetBranches) != 2 {
		t.Fatalf("msg=%q val=%v", msg, s.TargetBranches)
	}
}

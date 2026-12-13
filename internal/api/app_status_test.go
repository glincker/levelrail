package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
)

func TestSummarizeAppConditions(t *testing.T) {
	tests := []struct {
		name       string
		conditions []reconcile.Condition
		want       appStatusSummary
	}{
		{
			name:       "no conditions",
			conditions: nil,
			want:       appStatusSummary{Label: "No status yet", Variant: "muted"},
		},
		{
			name: "all true is healthy",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionTrue, Reason: "Deployed"},
			},
			want: appStatusSummary{Label: "Healthy", Variant: "success"},
		},
		{
			name: "a false condition needs attention regardless of others",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionTrue, Reason: "Deployed"},
				{Type: "EgressPolicyReady", Status: reconcile.ConditionFalse, Reason: "PolicyApplyFailed"},
			},
			want: appStatusSummary{Label: "Attention needed", Variant: "destructive", Reason: "PolicyApplyFailed"},
		},
		{
			name: "readiness pending reads as starting, not failed",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionFalse, Reason: "ReadinessPending", Message: "waiting"},
			},
			want: appStatusSummary{Label: "Starting", Variant: "muted", Reason: "ReadinessPending"},
		},
		{
			name: "a real failure still wins over a pending probe",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionFalse, Reason: "ReadinessPending"},
				{Type: "EgressPolicyReady", Status: reconcile.ConditionFalse, Reason: "PolicyApplyFailed"},
			},
			want: appStatusSummary{Label: "Attention needed", Variant: "destructive", Reason: "PolicyApplyFailed"},
		},
		{
			name: "a stopped deploy copy reads as stopped",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionUnknown, Reason: "RetainedDeployStopped"},
			},
			want: appStatusSummary{Label: "Stopped", Variant: "muted"},
		},
		{
			name: "suspended overrides everything else",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionUnknown, Reason: "Suspended"},
			},
			want: appStatusSummary{Label: "Stopped", Variant: "muted"},
		},
		{
			name: "an unconfigured optional feature does not block healthy",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionTrue, Reason: "AlreadyRunning"},
				{Type: "EgressPolicyReady", Status: reconcile.ConditionUnknown, Reason: "NotConfigured"},
			},
			want: appStatusSummary{Label: "Healthy", Variant: "success"},
		},
		{
			name: "a disabled optional integration does not block healthy",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionTrue, Reason: "Deployed"},
				{Type: "Ready", Status: reconcile.ConditionUnknown, Reason: "Disabled"},
			},
			want: appStatusSummary{Label: "Healthy", Variant: "success"},
		},
		{
			name: "an unverified side check does not block healthy",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionTrue, Reason: "Deployed"},
				{Type: "VolumesWritable", Status: reconcile.ConditionUnknown, Reason: "Unverified"},
			},
			want: appStatusSummary{Label: "Healthy", Variant: "success"},
		},
		{
			name: "an unwritable volume needs attention",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionTrue, Reason: "Deployed"},
				{Type: "VolumesWritable", Status: reconcile.ConditionFalse, Reason: "VolumeNotWritable", Message: "volume /app/.next/cache is not writable by user 1001"},
			},
			want: appStatusSummary{Label: "Attention needed", Variant: "destructive", Reason: "VolumeNotWritable", Message: "volume /app/.next/cache is not writable by user 1001"},
		},
		{
			name: "an app awaiting its first build is not deployed",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionUnknown, Reason: "AwaitingFirstBuild"},
			},
			want: appStatusSummary{Label: "Not deployed", Variant: "muted", Reason: "AwaitingFirstBuild", Message: notDeployedHint},
		},
		{
			name: "a genuinely pending unknown condition still reconciles",
			conditions: []reconcile.Condition{
				{Type: "Ready", Status: reconcile.ConditionUnknown, Reason: "PullingImage"},
			},
			want: appStatusSummary{Label: "Reconciling", Variant: "muted"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := summarizeAppConditions(tt.conditions); got != tt.want {
				t.Errorf("summarizeAppConditions() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

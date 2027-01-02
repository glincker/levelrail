package diagnose

import "testing"

func TestForCondition_CreateFailedKeepsReasonAndNextStep(t *testing.T) {
	got := ForCondition("CreateFailed", "port is already allocated\nsecond line")
	want := ConditionCause{Cause: "the container could not be created: port is already allocated", FixLabel: "Fix the cause, then restart", FixTarget: TargetOverview}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

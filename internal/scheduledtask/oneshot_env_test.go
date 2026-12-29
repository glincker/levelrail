package scheduledtask

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestRunner_RunAttempt_ExtraEnvReachesContainer(t *testing.T) {
	rt := &nativeRuntime{fakeRuntime: &fakeRuntime{}, outcomes: []docker.RunOutcome{{ContainerID: "c1", OutputCaptured: true}}}
	env := newJobEnv(t, rt, fakeSpecs{}, nil)
	task := env.task
	task.ExtraEnv = map[string]string{"REGION": "eu"}

	if _, err := env.runner.RunAttempt(context.Background(), task); err != nil {
		t.Fatalf("RunAttempt: %v", err)
	}
	if got := rt.specs[0].Env["REGION"]; got != "eu" {
		t.Fatalf("REGION = %q, want the override", got)
	}
}

func TestRunner_RunAttempt_MasksExtraEnvInStoredOutput(t *testing.T) {
	out := "saw fake5 then fake-part-tail9 then plain-long-value in eu, step 1 of 2, app-own-secret\n"
	rt := &nativeRuntime{fakeRuntime: &fakeRuntime{}, outcomes: []docker.RunOutcome{{ContainerID: "c1", Output: out, OutputCaptured: true}}}
	env := newJobEnv(t, rt, fakeSpecs{secrets: []string{"app-own-secret"}}, nil)
	task := env.task
	task.ExtraEnv = map[string]string{
		"API_TOKEN": "fake5", "FIRST": "fake-part", "SECOND": "fake-part-tail9", "LABEL": "plain-long-value",
		"REGION": "eu", "TOKEN_COUNT": "1", "EMPTY": "",
	}

	if _, err := env.runner.RunAttempt(context.Background(), task); err != nil {
		t.Fatalf("RunAttempt: %v", err)
	}
	got := env.lastRun(t).Output
	for _, masked := range []string{"fake5", "fake-part", "tail9", "plain-long-value", "app-own-secret"} {
		if strings.Contains(got, masked) {
			t.Errorf("output = %q, want %q masked", got, masked)
		}
	}
	if !strings.Contains(got, "in eu, step 1 of 2") {
		t.Errorf("output = %q, want short values left readable", got)
	}
}

func TestLimitsFromEnv_EnvMaskMinLength(t *testing.T) {
	for raw, want := range map[string]int{"12": 12, "0": defaultEnvMaskMinLength, "x": defaultEnvMaskMinLength} {
		got := LimitsFromEnv(func(k string) (string, bool) { return raw, k == "APP_JOBS_ENV_MASK_MIN_LENGTH" })
		if got.EnvMaskMinLength != want {
			t.Errorf("%q = %d, want %d", raw, got.EnvMaskMinLength, want)
		}
	}
}

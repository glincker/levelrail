package pipeline

import (
	"context"
	"strings"
	"testing"
)

func TestAPITriggerEmptyMapEnables(t *testing.T) {
	t.Parallel()
	def, issues := Validate([]byte("version: 1\non:\n  api: {}\njobs:\n  t:\n    image: a\n    steps:\n      - run: x\n"))
	if len(issues) > 0 || def == nil || !def.On.API {
		t.Fatalf("api: {} should enable the trigger, issues=%v", issues)
	}
	if _, issues := Validate([]byte("version: 1\non:\n  api: { x: 1 }\njobs:\n  t:\n    image: a\n    steps:\n      - run: x\n")); len(issues) == 0 || !strings.Contains(issues[0].String(), "on.api") {
		t.Fatalf("api with options must give a clear error, got %v", issues)
	}
}

func TestAPIRunRefusedWithoutAPITriggerAndHint(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	manual := h.save("version: 1\nname: m\non:\n  manual: {}\njobs:\n  t:\n    image: a\n    steps:\n      - run: x\n")
	if _, err := h.e.Start(context.Background(), manual, StartOptions{Trigger: TriggerAPI}); err == nil || !strings.Contains(err.Error(), "api: true") {
		t.Fatalf("token run of a manual-only pipeline must be refused with the YAML to add, got %v", err)
	}
}

package experimental

import (
	"slices"
	"strings"
	"testing"
)

func TestRuntimeToggle(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		feature Feature
		runtime bool
		want    bool
	}{
		{"off by default", "", ResourceAdvisor, false, false},
		{"settings turns it on", "", ResourceAdvisor, true, true},
		{"env wins over settings off", "resource-advisor", ResourceAdvisor, false, true},
		{"non toggleable ignores settings", "", Plugins, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvVar, tc.env)
			Reset()
			defer Reset()
			SetRuntime(tc.feature, tc.runtime)
			if got := Enabled(tc.feature); got != tc.want {
				t.Fatalf("Enabled = %v, want %v", got, tc.want)
			}
			if EnabledByEnv(tc.feature) != (tc.env != "") {
				t.Fatalf("EnabledByEnv wrong for env %q", tc.env)
			}
		})
	}
}

func TestToggleableListAndMessage(t *testing.T) {
	got := ToggleableList()
	if len(got) == 0 {
		t.Fatal("no toggleable features: ToggleableList in internal/experimental/runtime.go lost its source")
	}
	for i, f := range got {
		if !Toggleable(f) {
			t.Errorf("%s listed but not Toggleable", f)
		}
		if i > 0 && got[i-1] >= f {
			t.Errorf("ToggleableList must stay sorted and unique, %s follows %s", f, got[i-1])
		}
		if !strings.Contains(DisabledMessage(f), "Settings") {
			t.Errorf("%s beta message should point at Settings: edit its message in internal/experimental", f)
		}
	}
	for _, f := range All() {
		if Toggleable(f) != slices.Contains(got, f) {
			t.Errorf("%s: Toggleable and ToggleableList disagree", f)
		}
	}
	if !strings.Contains(DisabledMessage(IaC), "Settings") {
		t.Fatal("every feature message should point at Settings")
	}
}

func TestPendingForStartupWiredFeature(t *testing.T) {
	Set()
	defer Reset()
	if Pending(Plugins) {
		t.Fatal("nothing saved yet")
	}
	SetRuntime(Plugins, true)
	if Enabled(Plugins) || !Pending(Plugins) {
		t.Fatalf("saved on must wait for restart: enabled=%v pending=%v", Enabled(Plugins), Pending(Plugins))
	}
	ApplyAtBoot(Plugins, true)
	if !Enabled(Plugins) || Pending(Plugins) {
		t.Fatal("boot applies the saved choice")
	}
	SetRuntime(Plugins, false)
	if !Enabled(Plugins) || !Pending(Plugins) {
		t.Fatal("switching off also waits for restart")
	}
	SetRuntime(AIChat, true)
	if !Enabled(AIChat) || Pending(AIChat) {
		t.Fatal("live features apply at once")
	}
}

func TestDefaultOnSwitchableOff(t *testing.T) {
	defaultOn[ResourceAdvisor] = true
	defer delete(defaultOn, ResourceAdvisor)
	t.Setenv(EnvVar, "")
	Reset()
	defer Reset()
	if !Enabled(ResourceAdvisor) {
		t.Fatal("default on feature should be on with no choice")
	}
	SetRuntime(ResourceAdvisor, false)
	if Enabled(ResourceAdvisor) {
		t.Fatal("a Settings off choice must win over the default")
	}
	SetRuntime(ResourceAdvisor, true)
	if !Enabled(ResourceAdvisor) {
		t.Fatal("switching back on must work")
	}
	if Enabled(Plugins) {
		t.Fatal("a feature outside defaultOn stays off")
	}
	defaultOn[Plugins] = true
	defer delete(defaultOn, Plugins)
	Reset()
	if Enabled(Plugins) {
		t.Fatal("a non toggleable feature is never default on")
	}
}

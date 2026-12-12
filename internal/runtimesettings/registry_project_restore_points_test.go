package runtimesettings

import "testing"

func TestCheckRestoreSchedules(t *testing.T) {
	t.Parallel()
	if err := checkRestoreSchedules(`{"p":{"enabled":true,"cron":"0 3 * * *","keep":3}}`); err != nil {
		t.Fatalf("valid book refused: %v", err)
	}
	for name, v := range map[string]string{
		"keep zero": `{"p":{"cron":"0 3 * * *","keep":0}}`,
		"bad cron":  `{"p":{"cron":"nope","keep":2}}`,
		"not json":  `[1]`,
	} {
		if checkRestoreSchedules(v) == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

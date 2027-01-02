package catalog

import (
	"testing"

	"github.com/glincker/levelrail/internal/compose"
)

func TestUserDollarValuesReachTheAppUnchanged(t *testing.T) {
	m := Manifest{
		ID:      "x",
		Env:     []EnvPrompt{{Key: "PASS"}, {Key: "NOTE"}},
		Compose: "services:\n  web:\n    image: nginx\n    environment:\n      PASS: ${PASS}\n      NOTE: ${NOTE}\n",
	}
	check := func(body string, want map[string]string) {
		t.Helper()
		f, err := compose.Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		f.InterpVars = map[string]string{"X": "expanded"}
		none := func(string, string, string) error { return nil }
		if _, _, err := compose.ResolveMagicVars(f, func(string, string, int) (string, error) { return "gen", nil }, none); err != nil {
			t.Fatal(err)
		}
		answers, _, err := m.InstalledAnswers([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range answers {
			if got := f.Services["web"].Environment[a.Key]; got != want[a.Key] || a.Value != want[a.Key] {
				t.Errorf("%s: resolved %q, answer %q, want %q", a.Key, got, a.Value, want[a.Key])
			}
		}
	}
	want := map[string]string{"PASS": "ab$$cd", "NOTE": "p${X}q"}
	body, err := m.Render(InstallInput{Env: want}, false)
	if err != nil {
		t.Fatal(err)
	}
	check(body, want)
	next := map[string]string{"PASS": "z$$1", "NOTE": "p${X}q"}
	out, changes, _, err := m.Reconfigure([]byte(body), next, nil)
	if err != nil || len(changes) != 1 {
		t.Fatalf("changes = %+v, %v", changes, err)
	}
	check(string(out), next)
}

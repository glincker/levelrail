package catalog

import (
	"strings"
	"testing"
)

func TestReconfigureKeepsHandEdits(t *testing.T) {
	m := Manifest{
		ID:      "x",
		Env:     []EnvPrompt{{Key: "SITE"}, {Key: "USER_NAME"}},
		Domains: []DomainPrompt{{Service: "web"}},
		Compose: "services:\n  web:\n    image: nginx\n    environment:\n      - TITLE=${SITE}\n      - OWNER=${USER_NAME}\n",
	}
	installed := "services:\n  web:\n    image: nginx:custom # mine\n    environment:\n      - EXTRA=1\n      - OWNER=ann\n      - TITLE=old\n"

	answers, _, err := m.InstalledAnswers([]byte(installed))
	if err != nil || answers[0].Value != "old" || answers[1].Value != "ann" {
		t.Fatalf("answers = %+v, %v", answers, err)
	}
	body, changes, _, err := m.Reconfigure([]byte(installed), map[string]string{"SITE": "new"}, map[string]string{"web": "a.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"nginx:custom # mine", "EXTRA=1", "TITLE=new", "OWNER=ann", "web: a.example.com"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
	if len(changes) != 2 {
		t.Fatalf("changes = %+v", changes)
	}
}

func TestReconfigureDomainDefaultSurvivesOperatorValue(t *testing.T) {
	m := Manifest{
		ID:      "x",
		Env:     []EnvPrompt{{Key: "PUBLIC_URL", Default: "http://localhost:8000"}},
		Compose: "services:\n  x:\n    image: x:1\n    environment:\n      PUBLIC_URL: ${SERVICE_URL_X:-${PUBLIC_URL}}\n",
	}
	installed, err := m.Render(InstallInput{Env: map[string]string{"PUBLIC_URL": "https://a.example.com"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string]string{
		"https://b.example.com": "PUBLIC_URL: https://b.example.com",
		"http://localhost:8000": "PUBLIC_URL: ${SERVICE_URL_X:-http://localhost:8000}",
	} {
		body, _, kept, err := m.Reconfigure([]byte(installed), map[string]string{"PUBLIC_URL": value}, nil)
		if err != nil || len(kept) != 0 || !strings.Contains(string(body), want) {
			t.Errorf("Reconfigure(%q) = %q, %v, %v; want %q", value, body, kept, err, want)
		}
	}
}

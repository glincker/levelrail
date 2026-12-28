package repofix

import (
	"strings"
	"testing"
)

func TestPlanAllowedHosts(t *testing.T) {
	files := map[string]string{
		"config/environments/production.rb": "Rails.application.configure do\n  config.x = 1\nend\n",
		"manage.py":                         `os.environ.setdefault("DJANGO_SETTINGS_MODULE", "site.settings")`,
		"site/settings.py":                  "ALLOWED_HOSTS = ['localhost']\n",
	}
	read := func(p string) (string, bool, error) {
		s, ok := files[p]
		return s, ok, nil
	}
	for framework, want := range map[string]string{
		"rails":  "  config.hosts << \"app.example.com\"\nend\n",
		"django": "ALLOWED_HOSTS = ['localhost', 'app.example.com']\n",
	} {
		fixes, err := Plan(Source{}, Evidence{RejectedHost: "app.example.com", Framework: framework}, read)
		if err != nil || len(fixes) != 1 || !strings.Contains(fixes[0].After, want) {
			t.Errorf("%s: fixes = %+v, err = %v", framework, fixes, err)
		}
	}
	bad, err := Plan(Source{}, Evidence{RejectedHost: `a.com"; system("x`, Framework: "rails"}, read)
	if err != nil || len(bad) != 0 {
		t.Errorf("an unsafe host produced a change: %+v, %v", bad, err)
	}
}

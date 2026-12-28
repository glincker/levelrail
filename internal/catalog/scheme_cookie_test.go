package catalog

import (
	"testing"

	"github.com/glincker/levelrail/internal/compose"
)

func TestCookieFlagsFollowPublicScheme(t *testing.T) {
	cases := []struct{ id, service, key, https, http string }{
		{"n8n", "n8n", "N8N_SECURE_COOKIE", "true", "false"},
		{"n8n-postgres", "n8n", "N8N_SECURE_COOKIE", "true", "false"},
		{"n8n-ai-starter", "n8n", "N8N_SECURE_COOKIE", "true", "false"},
		{"n8n-queue", "n8n", "N8N_SECURE_COOKIE", "true", "false"},
		{"tinyauth", "tinyauth", "TINYAUTH_AUTH_SECURECOOKIE", "true", "false"},
		{"hatchet", "hatchet", "SERVER_AUTH_COOKIE_INSECURE", "false", "true"},
	}
	for _, c := range cases {
		tpl, ok := TemplateByID(c.id)
		if !ok {
			t.Fatalf("template %s missing", c.id)
		}
		for scheme, want := range map[string]string{"https": c.https, "http": c.http} {
			f, err := compose.Parse([]byte(tpl.Compose))
			if err != nil {
				t.Fatalf("%s: %v", c.id, err)
			}
			f.RuntimeDomains = map[string]string{c.service: "app.example.com"}
			f.PublicURL = func(host string) string { return scheme + "://" + host }
			gen := func(string, string, int) (string, error) { return "x", nil }
			persist := func(string, string, string) error { return nil }
			if _, _, err := compose.ResolveMagicVars(f, gen, persist); err != nil {
				t.Fatalf("%s: %v", c.id, err)
			}
			if got := f.Services[c.service].Environment[c.key]; got != want {
				t.Errorf("%s over %s: %s = %q, want %q", c.id, scheme, c.key, got, want)
			}
		}
	}
}

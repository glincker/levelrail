package catalog_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
)

func deployedServices(t *testing.T, body string) *compose.File {
	t.Helper()
	f, err := compose.Parse([]byte(body))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, _, err := compose.ResolveMagicVars(f, func(_, key string, _ int) (string, error) { return "generated-" + key, nil }, func(string, string, string) error { return nil }); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	return f
}

func TestRenderedTemplatesKeepNoUninterpolatedRequiredRefs(t *testing.T) {
	for _, tpl := range catalog.Templates() {
		body := tpl.Compose
		if tpl.Manifest != nil {
			rendered, err := tpl.Manifest.Render(catalog.InstallInput{}, true)
			if err != nil {
				t.Errorf("%s: render: %v", tpl.ID, err)
				continue
			}
			body = rendered
		}
		f, err := compose.Parse([]byte(body))
		if err != nil {
			t.Errorf("%s: parse: %v", tpl.ID, err)
			continue
		}
		// A required ref with no value must fail the deploy, never reach a container as text.
		if _, _, err := compose.ResolveMagicVars(f, func(_, key string, _ int) (string, error) { return "generated-" + key, nil }, func(string, string, string) error { return nil }); err != nil {
			continue
		}
		for name, svc := range f.Services {
			for key, v := range svc.Environment {
				if strings.Contains(v, ":?") {
					t.Errorf("%s: %s env %s still holds a required reference: %q", tpl.ID, name, key, v)
				}
			}
		}
	}
}

func TestNtfyTemplateStartsTheServer(t *testing.T) {
	tpl, ok := catalog.TemplateByID("ntfy")
	if !ok {
		t.Fatal("no ntfy template")
	}
	svc := deployedServices(t, tpl.Compose).Services["ntfy"]
	// The image entrypoint is bare ntfy, which only prints help.
	if got := strings.Join(append(append([]string{}, svc.Entrypoint...), svc.Command...), " "); !strings.Contains(got, "ntfy serve") {
		t.Fatalf("ntfy does not serve: %q", got)
	}
}

// The one-click path deploys the compose as written, so unset settings arrive as literal ${NAME}.
func TestMailStartScriptDropsLiteralPlaceholders(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	tpl, ok := catalog.TemplateByID("mail-mox")
	if !ok {
		t.Fatal("no mail-mox template")
	}
	svc := deployedServices(t, tpl.Compose).Services["mox"]
	script := svc.Command[0]
	from, to := strings.Index(script, "for v in MAIL_"), strings.Index(script, "[ -n \"$MAIL_FIRST_DOMAIN\" ]")
	if from < 0 || to < from {
		t.Fatalf("placeholder guard missing from the start script")
	}
	run := "set -e\n" + script[from:to] + "printf '%s|%s' \"${MAIL_TLS_CERT_FILE:-default}\" \"$MAIL_HOSTNAME\""
	cmd := exec.Command(sh, "-c", run) //nolint:gosec // fixed shell, script from the built-in template
	cmd.Env = append(os.Environ(), "MAIL_TLS_CERT_FILE="+svc.Environment["MAIL_TLS_CERT_FILE"], "MAIL_HOSTNAME=mail.example.com")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("run guard: %v", err)
	}
	if string(out) != "default|mail.example.com" {
		t.Fatalf("guard output = %q", out)
	}
}

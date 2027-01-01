package catalog

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
)

// Breaks when translation fills a variable the container's shell owns, using the
// scope a real app has: its plain env and every setting typed in the install form.
func TestCatalogKeepsContainerVariables(t *testing.T) {
	argv := func(s compose.Service) []string {
		out := slices.Concat([]string(s.Command), []string(s.Entrypoint))
		if s.Healthcheck != nil {
			out = append(out, s.Healthcheck.Test...)
		}
		return out
	}
	for _, tpl := range Templates() {
		body, typed := tpl.Compose, map[string]string{}
		if tpl.Manifest != nil {
			for _, p := range tpl.Manifest.Env {
				if !p.isFile() {
					typed[p.Key] = "typed-value"
				}
			}
			rendered, err := tpl.Manifest.Render(InstallInput{Env: typed}, false)
			if err != nil {
				t.Fatalf("%s: %v", tpl.ID, err)
			}
			body = rendered
		}
		resolve := func(vars map[string]string) *compose.File {
			f, err := compose.Parse([]byte(body))
			if err != nil {
				t.Fatalf("%s: %v", tpl.ID, err)
			}
			f.InterpVars = vars
			if _, _, err = compose.ResolveMagicVars(f,
				func(string, string, int) (string, error) { return "generated", nil },
				func(string, string, string) error { return nil }); err != nil {
				t.Fatalf("%s: %v", tpl.ID, err)
			}
			return f
		}
		source, err := compose.Parse([]byte(body))
		if err != nil {
			t.Fatalf("%s: %v", tpl.ID, err)
		}
		vars := maps.Clone(typed)
		for _, svc := range resolve(maps.Clone(typed)).Services {
			maps.Copy(vars, svc.Environment)
		}
		after := resolve(vars)
		for name, svc := range source.Services {
			before, got := argv(svc), argv(after.Services[name])
			if len(got) != len(before) {
				t.Fatalf("%s %s: %d argv entries became %d", tpl.ID, name, len(before), len(got))
			}
			for i, raw := range before {
				if strings.Contains(raw, "SERVICE_") || strings.Contains(strings.ReplaceAll(raw, "$$", ""), "${") {
					continue
				}
				if want := strings.ReplaceAll(raw, "$$", "$"); got[i] != want {
					t.Errorf("%s %s: container variable filled at translation: %q became %q", tpl.ID, name, want, got[i])
				}
			}
		}
	}
}

package catalog

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// These images ship no shell, so a shell, curl or wget check can never run inside them.
var shellLessImages = []string{"twinproduction/gatus", "henrygd/beszel", "vikunja/vikunja"}

func TestHealthcheck_ShellLessImagesAvoidShell(t *testing.T) {
	seen := map[string]bool{}
	for _, tpl := range Templates() {
		var doc struct {
			Services map[string]struct {
				Image       string `yaml:"image"`
				Healthcheck struct {
					Test []string `yaml:"test"`
				} `yaml:"healthcheck"`
			} `yaml:"services"`
		}
		if err := yaml.Unmarshal([]byte(tpl.Compose), &doc); err != nil {
			continue // other tests reject unparsable bodies
		}
		for name, svc := range doc.Services {
			repo, _, _ := strings.Cut(svc.Image, ":")
			for _, bare := range shellLessImages {
				if repo != bare {
					continue
				}
				seen[bare] = true
				check := svc.Healthcheck.Test
				if len(check) == 0 || check[0] == "NONE" {
					continue
				}
				if check[0] != "CMD" || len(check) < 2 || !strings.HasPrefix(check[1], "/") {
					t.Errorf("%s/%s: %s has no shell; use NONE or CMD with the image's own binary, got %v", tpl.ID, name, repo, check)
				}
			}
		}
	}
	for _, bare := range shellLessImages {
		if !seen[bare] {
			t.Errorf("no template uses %s; drop it from the list", bare)
		}
	}
}

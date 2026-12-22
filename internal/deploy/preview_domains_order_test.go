package deploy

import (
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func TestPreviewDomainsFromCompose_HostIsDeterministic(t *testing.T) {
	for i := 0; i < 30; i++ {
		submitted := map[string]spec.Service{
			"zeta":  {Build: spec.Build{Type: spec.BuildCompose}, Domains: []string{"z.example.com"}},
			"alpha": {Build: spec.Build{Type: spec.BuildCompose}, Domains: []string{"a.example.com"}},
		}
		services := map[string]spec.Service{"alpha-web": {Domains: []string{"x"}}, "zeta-web": {Domains: []string{"y"}}}
		previewDomainsFromCompose(services, submitted)
		got := services["alpha-web"].Domains
		if len(got) != 1 || got[0] != "a.example.com" {
			t.Fatalf("host must come from the first sorted compose key, got %v", got)
		}
	}
}

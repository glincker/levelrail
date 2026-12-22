package deploy

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func deployDomainCompose(t *testing.T, preview bool, outerDomains []string) map[string]store.DesiredService {
	t.Helper()
	sourceDir := t.TempDir()
	writeComposeFixture(t, sourceDir, "docker-compose.yml", `
x-levelrail-domains:
  web: evil.example.com
  api: other.example.com
services:
  web:
    build: ./web
    ports:
      - "8080:3000"
  api:
    image: nginx
    ports:
      - "9090:80"
`)
	svcStore := &fakeServiceStore{}
	p := New(&fakeBuilder{result: &build.Result{Tag: "irrelevant:sha"}}, svcStore, WithAppStore(newFakeAppStore()))
	_, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName:   "myapp",
		Services:  map[string]spec.Service{"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "docker-compose.yml"}, Domains: outerDomains}},
		SourceDir: sourceDir, CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp", Preview: preview,
	}, nil)
	if err != nil {
		t.Fatalf("DeploySpec() error = %v", err)
	}
	return svcStore.savedByName
}

func TestDeploySpec_PreviewComposeNeverClaimsItsOwnHosts(t *testing.T) {
	saved := deployDomainCompose(t, true, []string{"pr-3.example.com"})
	var hosts []string
	for _, svc := range saved {
		hosts = append(hosts, svc.Domains...)
	}
	if len(hosts) != 1 || hosts[0] != "pr-3.example.com" {
		t.Fatalf("preview hosts = %v, want exactly the one the preview was given", hosts)
	}
	if none := deployDomainCompose(t, true, nil); len(none["myapp-web"].Domains)+len(none["myapp-api"].Domains) != 0 {
		t.Fatalf("a preview with no host still claimed compose hosts: %+v", none)
	}
}

func TestDeploySpec_ProductionComposeKeepsItsHosts(t *testing.T) {
	saved := deployDomainCompose(t, false, nil)
	if got := saved["myapp-web"].Domains; len(got) != 1 || got[0] != "evil.example.com" {
		t.Errorf("web domains = %v, want the compose host", got)
	}
	if got := saved["myapp-api"].Domains; len(got) != 1 || got[0] != "other.example.com" {
		t.Errorf("api domains = %v, want the compose host", got)
	}
}

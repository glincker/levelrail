package configtranslate

import "testing"

func TestTranslateDevcontainer(t *testing.T) {
	res := Translate(map[string][]byte{".devcontainer/devcontainer.json": []byte(`{
	// comment
	"image": "mcr.microsoft.com/devcontainers/go:1.22",
	"features": {"ghcr.io/x/features/redis-server:1": {}},
	"forwardPorts": [8081,],
	"containerEnv": {"MODE": "dev", "API_TOKEN": "abc"},
	}`)})
	web, ok := res.Fragment.Services["web"]
	if !ok || web.Port != 8081 || web.Env["MODE"].Value != "dev" {
		t.Fatalf("service = %+v findings %+v", web, res.Findings)
	}
	if !web.Env["API_TOKEN"].Secret || web.Env["API_TOKEN"].Value != "" {
		t.Fatalf("secret kept: %+v", web.Env["API_TOKEN"])
	}
	if res.Fragment.Databases["redis"].Engine != "redis" {
		t.Fatalf("databases = %+v", res.Fragment.Databases)
	}
}

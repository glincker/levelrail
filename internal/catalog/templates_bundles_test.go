package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
)

// Every app that mounts media must get the same volume, not a per service copy.
func TestBundlesShareOneMediaVolume(t *testing.T) {
	for id, users := range map[string]int{"media-bundle": 5, "smart-home-bundle": 2} {
		tpl, ok := TemplateByID(id)
		if !ok {
			t.Fatalf("%s missing", id)
		}
		f, err := compose.Parse([]byte(tpl.Compose))
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		svcs, _, err := compose.ToDesiredServices(id, f)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		names, mounts := map[string]bool{}, 0
		for _, s := range svcs {
			for _, v := range s.Volumes {
				if strings.HasSuffix(v.Name, "-media") {
					names[v.Name] = true
					mounts++
				}
			}
		}
		if mounts != users+1 || len(names) != 1 {
			t.Errorf("%s: %d media mounts over volumes %v, want %d over one", id, mounts, names, users+1)
		}
	}
}

// A flow editor reachable on a public address is a remote shell.
func TestNodeRedRequiresPassword(t *testing.T) {
	for _, id := range []string{"node-red", "smart-home-bundle"} {
		tpl, ok := TemplateByID(id)
		if !ok {
			t.Fatalf("%s missing", id)
		}
		f, err := compose.Parse([]byte(tpl.Compose))
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		svc := f.Services["nodered"]
		if len(svc.Files) != 1 || !strings.Contains(svc.Files[0].Content, "adminAuth") {
			t.Fatalf("%s: node-red has no adminAuth settings: %+v", id, svc.Files)
		}
		if svc.Environment["NODE_RED_PASSWORD"] != "$SERVICE_PASSWORD_NODERED" || !slices.Contains(svc.Command, svc.Files[0].Path) {
			t.Fatalf("%s: settings file or password not wired: %v %v", id, svc.Command, svc.Environment)
		}
	}
}

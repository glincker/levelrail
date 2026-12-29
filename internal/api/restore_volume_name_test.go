package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestLongerVolumePrefixApp(t *testing.T) {
	t.Parallel()
	services := []store.DesiredService{{Name: "web"}, {Name: "web-api"}, {Name: "w"}}
	for name, want := range map[string]string{
		"app-web-data2":    "",
		"app-web-apidata":  "",
		"app-web-api-data": "web-api",
	} {
		if got := longerVolumePrefixApp(name, "web", services); got != want {
			t.Errorf("longerVolumePrefixApp(%q) = %q, want %q", name, got, want)
		}
	}
}

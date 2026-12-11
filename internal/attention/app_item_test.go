package attention

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppItemNamesCause(t *testing.T) {
	var a apiclient.AppStatusEntry
	a.Name = "web"
	a.Status.Label, a.Status.Variant = "Attention needed", "destructive"
	a.Status.Cause, a.Status.Fix, a.Status.FixTarget = "a required secret is not set", "Set the secret", "environment"
	got := Build(Input{Apps: []apiclient.AppStatusEntry{a}})
	if len(got) != 1 || got[0].Title != "web: a required secret is not set" || got[0].Action != "Set the secret" || got[0].Link != "/apps/web/environment" {
		t.Fatalf("got %+v", got)
	}
}

package api

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/kit/upgrade"
)

func TestReleaseIncomplete(t *testing.T) {
	cases := []struct {
		name   string
		assets []string
		want   bool
	}{
		{"unknown assets", nil, false},
		{"language packs only", []string{"lang-de.tar.gz"}, true},
		{"unsigned", []string{upgrade.ChecksumsAsset}, true},
		{"no checksums", []string{upgrade.SignatureAsset}, true},
		{"full", []string{upgrade.ChecksumsAsset, upgrade.SignatureAsset, "lang-de.tar.gz"}, false},
	}
	for _, c := range cases {
		if got := releaseIncomplete(c.assets); got != c.want {
			t.Errorf("%s: incomplete = %v, want %v", c.name, got, c.want)
		}
	}
}

// Not parallel: it overrides the build version.
func TestIncompleteReleaseIsNotOffered(t *testing.T) {
	setVersion(t, "v9.0.0")
	cases := []struct {
		name    string
		assets  []string
		offered bool
	}{
		{"language packs only", []string{"lang-de.tar.gz"}, false},
		{"complete", []string{upgrade.ChecksumsAsset, upgrade.SignatureAsset}, true},
	}
	for _, c := range cases {
		rt, db := newTestRouter(t)
		rt.fetchLatestRelease = func(context.Context) (*githubRelease, error) { return releaseWithAssets(c.assets...), nil }
		got := getUpdatesOK(t, rt, loginTestSession(t, rt, db))
		if got.UpdateAvailable != c.offered || got.LatestVersion == nil {
			t.Errorf("%s: updates = %+v, want offered %v", c.name, got, c.offered)
		}
		center := newUpdateClass(updateClassPlatform, "/settings/updates")
		if err := rt.updateCenterPlatform(httptest.NewRequest("GET", "/api/v1/update-center", nil), &center); err != nil {
			t.Fatal(err)
		}
		center.finish()
		if (len(center.Items) == 1) != c.offered || (!c.offered && center.Note != releaseIncompleteNote) {
			t.Errorf("%s: update center = %+v, want offered %v", c.name, center, c.offered)
		}
	}
}

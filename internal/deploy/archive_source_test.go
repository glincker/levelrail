package deploy

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestPickReleaseAsset(t *testing.T) {
	sum := strings.Repeat("a", 64)
	body := []byte(`{"tag_name":"v2","assets":[{"name":"app.tar.gz","browser_download_url":"https://x/app.tar.gz","digest":"sha256:` + sum + `"},{"name":"bare.zip","browser_download_url":"https://x/bare.zip"}]}`)
	got, err := PickReleaseAsset(body, "app.*")
	if err != nil || got.Version != "v2" || got.SHA256 != sum {
		t.Fatalf("asset = %+v, %v", got, err)
	}
	if _, err := PickReleaseAsset(body, "bare.zip"); err == nil {
		t.Error("an asset without a checksum must be refused")
	}
}

func TestValidateArchiveSourceNeedsChecksum(t *testing.T) {
	s := store.AppArchiveSource{Kind: store.ArchiveSourceURL, URL: "https://x/a.zip", BuildType: "static"}
	if err := ValidateArchiveSource(&s); err == nil {
		t.Error("a url source without sha256 must be refused")
	}
}

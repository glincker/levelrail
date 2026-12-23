package bundle

import (
	"strings"
	"testing"
)

func TestServerDigestOnlyTrustsTheOfficialImageOfThatRelease(t *testing.T) {
	good := "sha256:" + strings.Repeat("a", 64)
	entry := func(ref, digest string) *ImagesIndex {
		return &ImagesIndex{Version: "v1.2.0", Images: []IndexImage{{Ref: ref, Arch: "amd64", Digest: digest}}}
	}
	for name, tt := range map[string]struct {
		idx     *ImagesIndex
		version string
		ok      bool
	}{
		"official":       {entry("ghcr.io/acme/rail:1.2.0", good), "v1.2.0", true},
		"replayed index": {entry("ghcr.io/acme/rail:1.2.0", good), "v1.3.0", false},
		"another image":  {entry("ghcr.io/acme/rail-agent:1.2.0", good), "v1.2.0", false},
		"no digest":      {entry("ghcr.io/acme/rail:1.2.0", ""), "v1.2.0", false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := tt.idx.ServerDigest("Acme/rail", tt.version, "amd64")
			if (err == nil) != tt.ok || (tt.ok && got != good) {
				t.Fatalf("digest = %q, err = %v", got, err)
			}
		})
	}
}

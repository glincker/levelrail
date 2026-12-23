package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/store"
)

func TestClientPlatformFromUserAgent(t *testing.T) {
	for ua, want := range map[string]store.ClientPlatform{
		"levelrail-cli/v1.2.3 (darwin/arm64)":                       {OS: "darwin", Arch: "arm64", Version: "v1.2.3"},
		"levelrail-cli/dev (windows/amd64)":                         {OS: "windows", Arch: "amd64", Version: "dev"},
		"levelrail-cli/v1.2.3":                                      {},
		"levelrail-cli/v1 (plan9/amd64)":                            {},
		"levelrail-cli/" + strings.Repeat("9", 41) + " (linux/arm)": {},
		"levelrail-cli/<script> (linux/arm64)":                      {},
		"Mozilla/5.0 (Macintosh)":                                   {},
	} {
		if got := clientPlatformFromUserAgent(ua); got != want {
			t.Errorf("%q: got %+v, want %+v", ua, got, want)
		}
	}
	if got := clientPlatformFromUserAgent(apiclient.CLIUserAgent("v2")); got.Version != "v2" || got.OS == "" {
		t.Errorf("real CLI user agent not parsed: %+v", got)
	}
}

package runtimesettings

import (
	"context"
	"testing"
)

func TestPreviewDomainSettingsDefaultsOff(t *testing.T) {
	want := map[string]string{
		KeyPreviewsDomain:             "",
		KeyPreviewsDomainNameStyle:    "pr",
		KeyPreviewsDomainCollisions:   "9",
		KeyPreviewsDomainPrivateIP:    "warn",
		KeyPreviewsDomainResolverWait: "3s",
		KeyPreviewsDomainCertWarnDays: "14",
		KeyPreviewsDomainProxied:      "false",
		KeyPreviewsDomainStateTTL:     "10m",
	}
	seen := 0
	for _, d := range Definitions() {
		if v, ok := want[d.Key]; ok {
			seen++
			if d.Default != v {
				t.Errorf("%s default %q want %q", d.Key, d.Default, v)
			}
			if d.Apply != ApplyLive || d.Env == "" {
				t.Errorf("%s must be live with an env seed", d.Key)
			}
		}
	}
	if seen != len(want) {
		t.Fatalf("found %d of %d keys", seen, len(want))
	}
}

func TestPreviewDomainCheck(t *testing.T) {
	for _, v := range []string{"preview", "*.preview.example.com", "Preview.example.com", "a..b", "-a.example.com", "a b.example.com", "co.uk", "github.io"} {
		if previewDomainCheck(v) == nil {
			t.Errorf("%q accepted", v)
		}
	}
	for _, v := range []string{"", "preview.example.com", "pr-1.dev.example.co.uk"} {
		if err := previewDomainCheck(v); err != nil {
			t.Errorf("%q refused: %v", v, err)
		}
	}
}

func TestPreviewDomainReservedAndTimeout(t *testing.T) {
	if previewReservedItemCheck("Bad_Label") == nil || previewReservedItemCheck("www") != nil {
		t.Error("reserved item check wrong")
	}
	for _, v := range []string{"0s", "10ms", "2m", "x"} {
		if previewResolverTimeoutCheck(v) == nil {
			t.Errorf("%q accepted", v)
		}
	}
	if err := previewResolverTimeoutCheck("3s"); err != nil {
		t.Error(err)
	}
}

// Operators write the reserved labels with commas, the same form the update channels use.
func TestPreviewDomainReservedCommaEnvSeed(t *testing.T) {
	svc := New(newFakeStore(), envOf(map[string]string{"APP_PREVIEWS_DOMAIN_RESERVED_LABELS": "www,docs,shop"}))
	got := svc.List(context.Background(), KeyPreviewsDomainReserved)
	if len(got) != 3 || got[0] != "www" || got[1] != "docs" || got[2] != "shop" {
		t.Fatalf("reserved labels = %v, want [www docs shop]", got)
	}
}

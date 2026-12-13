package api

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

func TestDiscoverMirrorsPrefersNewestTag(t *testing.T) {
	orig := discoverMirror
	t.Cleanup(func() { discoverMirror = orig })
	tags := map[string]string{"a": "v1.7.4", "b": "v1.7.10", "c": "v1.7.9"}
	discoverMirror = func(_ context.Context, entry, _ string) (selfupgrade.Discovered, error) {
		return selfupgrade.Discovered{Tag: tags[entry]}, nil
	}
	got, err := discoverMirrors(context.Background(), []string{"a", "b", "c"}, selfupgrade.ListingChannelStable)
	if err != nil || got.Tag != "v1.7.10" {
		t.Fatalf("got %+v err %v", got, err)
	}
}

func TestDiscoverMirrorsFallsThroughInOrder(t *testing.T) {
	orig := discoverMirror
	t.Cleanup(func() { discoverMirror = orig })
	var asked []string
	discoverMirror = func(_ context.Context, entry, _ string) (selfupgrade.Discovered, error) {
		asked = append(asked, entry)
		if entry != "https://m3.test|https://meta.test/latest.json" {
			return selfupgrade.Discovered{}, errors.New("down")
		}
		return selfupgrade.Discovered{Tag: "v1.7.5"}, nil
	}
	got, err := discoverMirrors(context.Background(), []string{"https://m1.test", "https://m2.test", "https://m3.test|https://meta.test/latest.json", "https://m4.test"}, selfupgrade.ListingChannelStable)
	if err != nil || got.Tag != "v1.7.5" || len(asked) != 4 {
		t.Fatalf("got %+v err %v asked %v", got, err, asked)
	}
	if _, err := discoverMirrors(context.Background(), nil, selfupgrade.ListingChannelStable); err == nil {
		t.Fatal("no mirrors must fail")
	}
}

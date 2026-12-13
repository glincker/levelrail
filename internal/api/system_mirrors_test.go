package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

func TestProbeMirrorsMarksStaleAndDown(t *testing.T) {
	old := discoverMirror
	defer func() { discoverMirror = old }()
	tags := map[string]string{"https://a": "v1.7.5", "https://b": "v1.7.4"}
	discoverMirror = func(_ context.Context, e, _ string) (selfupgrade.Discovered, error) {
		if tag, ok := tags[e]; ok {
			return selfupgrade.Discovered{Tag: tag}, nil
		}
		return selfupgrade.Discovered{}, errors.New("down")
	}
	got := probeMirrors(context.Background(), []string{"https://a", "https://b", "https://c"}, "stable", time.Second)
	if got[0].Behind || !got[1].Behind || got[2].OK || got[2].Error == "" {
		t.Fatalf("unexpected %+v", got)
	}
}

package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/search"
)

func TestSearchWeightDefaultsMatchSettings(t *testing.T) {
	rt, _ := newTestRouter(t)
	if got, want := rt.searchWeights(context.Background()), search.DefaultWeights(); got != want {
		t.Errorf("settings give %+v, the search package defaults to %+v", got, want)
	}
}

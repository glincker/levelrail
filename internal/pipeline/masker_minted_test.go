package pipeline

import (
	"fmt"
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
)

func TestMintedTokensAreEvictedPerOwner(t *testing.T) {
	t.Setenv("APP_SECRETMASK_MAX_VALUES_PER_OWNER", "2")
	r := secretmask.New()
	for i := range 5 {
		r.AddOwned("pipeline-token:web", fmt.Sprintf("minted-token-%04d", i))
	}
	if r.Len() != 2 {
		t.Fatalf("Len = %d, want 2", r.Len())
	}
	m := &masker{}
	m.addMinted("web", "minted-token-local")
	if got := m.mask("x minted-token-local"); got != "x ***" {
		t.Errorf("mask() = %q", got)
	}
}

package dokkussh

import (
	"errors"
	"testing"
)

func TestAllowedOnlyReadOnlySubcommands(t *testing.T) {
	for _, ok := range [][]string{{"apps:list"}, {"config:export", "blog"}, {"postgres:list"}, {"redis:links", "cache-1"}} {
		if err := allowed(ok); err != nil {
			t.Errorf("%v refused: %v", ok, err)
		}
	}
	for _, bad := range [][]string{{}, {"config:set", "blog"}, {"apps:destroy", "blog"}, {"config:export", "blog;id"}, {"config:export", "$(id)"}, {"postgres:destroy", "x"}, {"a:b:list"}} {
		if err := allowed(bad); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%v allowed: %v", bad, err)
		}
	}
}

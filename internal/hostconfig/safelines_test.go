package hostconfig

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/deviceconfig"
)

func TestSafeLines(t *testing.T) {
	got := SafeLines([]deviceconfig.Line{
		{Op: "-", Text: "live only"},
		{Op: "+", Text: "port = 22"},
		{Op: "+", Text: "password = " + redactedValue},
	})
	if !slices.Equal(got, []string{"port = 22"}) {
		t.Fatalf("got %q", got)
	}
}

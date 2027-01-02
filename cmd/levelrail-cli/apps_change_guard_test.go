package main

import (
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintChangeGuard(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	printChangeGuard(&b, apiclient.ChangeGuard{
		Verdict: "cannot_tell", Message: "no samples since the change", Revision: 3,
		Changes: []apiclient.ChangeGuardField{{Kind: "env", Field: "MODE"}},
	}, time.Now())
	for _, want := range []string{"cannot tell", "no samples since the change", "revision 3 (env MODE)", "not final"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, b.String())
		}
	}
}

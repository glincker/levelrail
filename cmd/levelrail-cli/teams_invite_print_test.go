package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintNewTeamInviteSaysWhetherItWasEmailed(t *testing.T) {
	for _, tc := range []struct {
		queued bool
		want   string
	}{{true, "also being emailed to a@x.test"}, {false, "Not emailed: send it to a@x.test yourself"}} {
		var out bytes.Buffer
		printNewTeamInvite(&out, apiclient.TeamInviteResource{Email: "a@x.test", Token: "secret-1", EmailQueued: tc.queued})
		if !strings.Contains(out.String(), tc.want) {
			t.Errorf("queued=%v: output %q, want %q", tc.queued, out.String(), tc.want)
		}
	}
}

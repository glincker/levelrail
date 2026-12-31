package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRootGuard(t *testing.T) {
	oldUID, oldOwner, oldOS := geteuid, ownerUID, guardGOOS
	t.Cleanup(func() { geteuid, ownerUID, guardGOOS = oldUID, oldOwner, oldOS })
	guardGOOS = "darwin"
	owner := 501
	ownerUID = func(string) (int, bool) { return owner, true }
	for _, tc := range []struct {
		uid, owner int
		args       []string
		want       string
	}{
		{0, 501, []string{"init"}, "without sudo"},
		{0, 501, []string{"status"}, ""},
		{0, 501, []string{"autostart", "status"}, ""},
		{501, 501, []string{"start"}, ""},
		{501, 0, []string{"start"}, "chown"},
	} {
		geteuid, owner = func() int { return tc.uid }, tc.owner
		var out bytes.Buffer
		if got := rootGuard(&out, "lr", "vm", tc.args, "/data"); got != (tc.want != "") || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%+v: %v %q", tc, got, out.String())
		}
	}
}

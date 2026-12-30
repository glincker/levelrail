package logargs

import (
	"strings"
	"testing"
	"time"
)

func TestCommand(t *testing.T) {
	got, err := Command(Options{Unit: "engine", Lines: 50, Since: "10m", Errors: true, Follow: true}, time.Unix(1000, 0))
	if err != nil || strings.Join(got, " ") != "sudo journalctl -u docker -n 50 --no-pager --since @400 -p err -f" {
		t.Fatalf("got %v, %v", got, err)
	}
	for _, bad := range []Options{{Unit: "ssh"}, {Since: "yesterday; rm -rf /"}, {Since: "-1m"}, {Lines: -1}} {
		if _, err := Command(bad, time.Unix(0, 0)); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}

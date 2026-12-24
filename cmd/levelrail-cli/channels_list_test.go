package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintNotificationChannelsTableFailingStreak(t *testing.T) {
	var out bytes.Buffer
	printNotificationChannelsTable(&out, []notificationChannelResource{{ID: "chn_ok", Name: "ok"}})
	if strings.Contains(out.String(), "--failing") {
		t.Errorf("healthy channels got a hint:\n%s", out.String())
	}

	out.Reset()
	printNotificationChannelsTable(&out, []notificationChannelResource{{ID: "chn_ok", Name: "ok"}, {ID: "chn_bad", Name: "bad", FailingStreak: 7}})
	for _, want := range []string{"FAILING", "7", "channels deliveries chn_bad --failing"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
}

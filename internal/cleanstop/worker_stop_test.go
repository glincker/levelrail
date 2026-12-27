package cleanstop

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestWorkerStopIsKeptApartFromWeb(t *testing.T) {
	for _, tc := range []struct{ container, kind, worker string }{
		{"web-0a1b2c3d", store.AppEventContainerStop, ""},
		{"web_p_queue-0a1b2c3d", store.AppEventWorkerStop, "queue"},
		{"web_p_queue-high-0a1b2c3d-r1", store.AppEventWorkerStop, "queue-high"},
	} {
		e := Stop{App: "web", Container: tc.container, Forced: true, Seconds: 10, Wait: 10}.Event()
		if e.Kind != tc.kind {
			t.Errorf("%s: kind %q, want %q", tc.container, e.Kind, tc.kind)
		}
		if tc.worker != "" && !strings.HasPrefix(e.Title, "Worker "+tc.worker+": ") {
			t.Errorf("%s: title %q", tc.container, e.Title)
		}
		if _, ok := FromEvent(e); !ok {
			t.Errorf("%s: detail %q does not read back", tc.container, e.Detail)
		}
	}
}

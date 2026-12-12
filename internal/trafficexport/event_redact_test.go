package trafficexport

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/accesslog"
)

func TestNewEventRedactsHookSecrets(t *testing.T) {
	ev := NewEvent("", accesslog.AccessRecord{Path: "/api/v1/hooks/calendar/s3cret.ics"})
	if strings.Contains(ev.Path, "s3cret") {
		t.Errorf("exported path keeps the token: %s", ev.Path)
	}
}

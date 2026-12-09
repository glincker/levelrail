package appsleep

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type napRows map[string]store.AppSleep

func (r napRows) GetAppSleep(_ context.Context, name string) (store.AppSleep, error) {
	return r[name], nil
}

func TestNapsPerStackMember(t *testing.T) {
	rows := napRows{
		"web": {IdleMinutes: 30, Mode: store.SleepModeNap},
		"db":  {IdleMinutes: 30, Mode: store.SleepModeDeep},
	}
	for member, want := range map[string]bool{"web": true, "db": false, "cache": true} {
		if got := naps(context.Background(), rows, "web", member); got != want {
			t.Errorf("naps(%s) = %v, want %v", member, got, want)
		}
	}
}

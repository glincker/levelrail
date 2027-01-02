package application

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/instantundo"
	"github.com/glincker/levelrail/internal/store"
)

func TestDrainTrackerInstantUndoStatus(t *testing.T) {
	now := time.Now()
	cfg := instantundo.Config{Enabled: true, Window: time.Hour}
	for _, tt := range []struct {
		name     string
		cfg      instantundo.Config
		age      time.Duration
		print    string
		unparked bool
		edit     func(*store.DesiredService)
		want     instantundo.Code
	}{
		{name: "parked release is ready", cfg: cfg, print: "same"},
		{name: "switch off", cfg: instantundo.Config{}, print: "same", want: instantundo.CodeDisabled},
		{name: "window passed", cfg: cfg, age: 2 * time.Hour, print: "same", want: instantundo.CodeExpired},
		{name: "config changed since park", cfg: cfg, print: "other", want: instantundo.CodeConfigChanged},
		{name: "nothing parked", cfg: cfg, unparked: true, want: instantundo.CodeNoRelease},
		{
			name: "writable volume", cfg: cfg, unparked: true, want: instantundo.CodeVolumes,
			edit: func(d *store.DesiredService) { d.Volumes = []store.ServiceVolume{{}} },
		},
		{
			name: "database attached", cfg: cfg, unparked: true, want: instantundo.CodeSchemaUnknown,
			edit: func(d *store.DesiredService) { d.DatabaseAttachment = &store.DatabaseAttachment{} },
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			desired := store.DesiredService{Name: "web", Port: 80, Replicas: 1}
			if tt.edit != nil {
				tt.edit(&desired)
			}
			tracker := NewDrainTracker()
			if !tt.unparked {
				tracker.moved("web", "v1")
				tracker.moved("web", "v2")
				tracker.recordPrint("web", "v2", tt.print)
				tracker.setParked("web", parkedRelease{release: "v1", serving: "v2", fingerprint: "same", at: now.Add(-tt.age), replicas: 1})
			}
			got := tracker.InstantUndoStatus(&desired, tt.cfg, false, now)
			if got.Code != tt.want || got.Ready != (tt.want == "") {
				t.Fatalf("InstantUndoStatus() = %+v, want code %q", got, tt.want)
			}
			if got.Ready != (got.HeldUntil != nil) || got.Ready == (got.Reason != "") {
				t.Errorf("InstantUndoStatus() = %+v, want held_until only when ready and a reason only when not", got)
			}
		})
	}
}

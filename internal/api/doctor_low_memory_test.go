package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/profile"
)

func TestDoctorCheckLowMemory(t *testing.T) {
	for _, tt := range []struct {
		name  string
		total int64
		prof  profile.Profile
		want  string
	}{
		{"1 GiB standard warns", 1 << 30, profile.Standard, doctorStatusWarn},
		{"1 GiB minimal ok", 1 << 30, profile.Minimal, doctorStatusOK},
		{"4 GiB standard ok", 4 << 30, profile.Standard, doctorStatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rt, _ := newDoctorTestRouter(t)
			rt.doctorHostMemory = func() (int64, int64, error) { return tt.total, tt.total, nil }
			old := lowMemoryProfile
			lowMemoryProfile = func() profile.Profile { return tt.prof }
			t.Cleanup(func() { lowMemoryProfile = old })
			if c := rt.doctorCheckLowMemory(t.Context()); c.Status != tt.want {
				t.Errorf("status = %q, want %q", c.Status, tt.want)
			}
		})
	}
}

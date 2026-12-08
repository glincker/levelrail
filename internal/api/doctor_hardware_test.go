package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/hwhealth"
)

func TestHardwareCheckStatus(t *testing.T) {
	hot := hwhealth.Report{Sources: 1, TemperatureRead: true, HottestZone: hwhealth.Zone{Name: "cpu", Celsius: 90}}
	cases := []struct {
		name   string
		report hwhealth.Report
		want   string
	}{
		{"nothing readable", hwhealth.Report{}, doctorStatusUnknown},
		{"healthy", hwhealth.Report{Sources: 2}, doctorStatusOK},
		{"hot", hot, doctorStatusWarn},
		{"corrected memory errors", hwhealth.Report{Sources: 1, CorrectedMem: 3}, doctorStatusWarn},
		{"degraded array", hwhealth.Report{Sources: 1, DegradedArrays: []string{"md0"}}, doctorStatusFail},
		{"read only disk", hwhealth.Report{Sources: 1, ReadOnlyMounts: []string{"/"}}, doctorStatusFail},
	}
	for _, tc := range cases {
		if got := hardwareCheck(tc.report, 85); got.Status != tc.want {
			t.Errorf("%s: status = %s, want %s (%s)", tc.name, got.Status, tc.want, got.Message)
		}
	}
}

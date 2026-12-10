package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/hwhealth"
)

var testHardwareLimits = hardwareLimits{sensorTemp: 85, diskTemp: 60, badSectors: 1, mediaErrors: 1, usedPercent: 90}

func TestHardwareCheckDisks(t *testing.T) {
	yes, no := true, false
	n := func(v int64) *int64 { return &v }
	cases := []struct {
		name string
		disk hwhealth.Disk
		want string
		text string
	}{
		{"healthy", hwhealth.Disk{Name: "sda", Passed: &yes, Pending: n(0), Celsius: n(34)}, doctorStatusOK, "sda: passed"},
		{"failing", hwhealth.Disk{Name: "sda", Passed: &no}, doctorStatusFail, "sda: FAILING"},
		{"pending sectors", hwhealth.Disk{Name: "sda", Passed: &yes, Pending: n(8)}, doctorStatusWarn, "pending sectors 8"},
		{"worn nvme", hwhealth.Disk{Name: "nvme0n1", Passed: &yes, PercentUsed: n(95)}, doctorStatusWarn, "endurance used 95%"},
		{"hot", hwhealth.Disk{Name: "sda", Passed: &yes, Celsius: n(60)}, doctorStatusWarn, "temperature 60 C"},
		{"unreadable", hwhealth.Disk{Name: "sda", Unavailable: "permission denied"}, doctorStatusUnknown, "permission denied"},
	}
	for _, tc := range cases {
		got := hardwareCheck(hwhealth.Report{SMART: hwhealth.SMART{Disks: []hwhealth.Disk{tc.disk}}}, testHardwareLimits)
		if got.Status != tc.want || !strings.Contains(got.Evidence, tc.text) {
			t.Errorf("%s: status = %s want %s, evidence %q", tc.name, got.Status, tc.want, got.Evidence)
		}
	}
	got := hardwareCheck(hwhealth.Report{Sources: 1, SMART: hwhealth.SMART{Unavailable: "smartctl is not installed"}}, testHardwareLimits)
	if got.Status != doctorStatusOK || !strings.Contains(got.Evidence, "smartctl is not installed") {
		t.Errorf("no tool: status = %s, evidence %q", got.Status, got.Evidence)
	}
}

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
		if got := hardwareCheck(tc.report, testHardwareLimits); got.Status != tc.want {
			t.Errorf("%s: status = %s, want %s (%s)", tc.name, got.Status, tc.want, got.Message)
		}
	}
}

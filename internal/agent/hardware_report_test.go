package agent

import (
	"context"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/glincker/levelrail/internal/hwhealth"
)

func TestHardwareReportCachesSMARTAndRoundTrips(t *testing.T) {
	now, reads, passed := time.Unix(1700000000, 0), 0, false
	h := &hardwareReader{
		goos: "linux", now: func() time.Time { return now }, interval: time.Hour, timeout: time.Second,
		collect: func(string) hwhealth.Report { return hwhealth.Report{Sources: 1, DegradedArrays: []string{"md2\x1b"}} },
		smart: func(ctx context.Context) hwhealth.SMART {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("SMART read has no timeout")
			}
			reads++
			return hwhealth.SMART{Disks: []hwhealth.Disk{{Name: "sda", Passed: &passed}}}
		},
	}
	h.read(context.Background())
	now = now.Add(time.Minute)
	got := hardwareFromPB(hardwareToPB(h.read(context.Background())))
	if reads != 1 || got.DegradedArrays[0] != "md2" || got.SMART.Disks[0].Passed == nil || *got.SMART.Disks[0].Passed || got.SMART.Disks[0].Pending != nil {
		t.Errorf("reads=%d got %+v", reads, got)
	}
	now = now.Add(time.Hour)
	h.read(context.Background())
	if reads != 2 {
		t.Errorf("reads after an hour = %d", reads)
	}
	h.goos = "darwin"
	if h.read(context.Background()) != nil || hardwareFromPB(nil) != nil {
		t.Error("unread hardware must stay absent")
	}
}

func TestHardwareReportWithInvalidUTF8StillMarshals(t *testing.T) {
	in := &hwhealth.Report{
		Sources: 1, ReadOnlyMounts: []string{"/mnt/\xff"}, DegradedArrays: []string{"md\xfe"},
		SMART: hwhealth.SMART{Disks: []hwhealth.Disk{{Name: "sd\xff", Unavailable: "\xff"}}},
	}
	if _, err := proto.Marshal(hardwareToPB(in)); err != nil {
		t.Fatalf("marshal: %v", err)
	}
}

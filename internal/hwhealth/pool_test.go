package hwhealth

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestParsePools(t *testing.T) {
	pools := parseZpoolList("tank\t100\t40\tDEGRADED\n")
	if len(pools) != 1 || pools[0].Healthy() || pools[0].UsedBytes != 40 {
		t.Fatalf("pools = %+v", pools)
	}
	errs, scrub := parseZpoolStatus(" scan: scrub repaired 0B\nconfig:\n\tNAME STATE READ WRITE CKSUM\n\ttank ONLINE 0 0 0\n\t  sda ONLINE 1 0 2\nerrors: No known data errors\n")
	if errs != 3 || scrub != "scrub repaired 0B" {
		t.Errorf("errs = %d scrub = %q", errs, scrub)
	}
	mounts := btrfsMounts("36 1 0:30 / /data rw - btrfs /dev/sdb rw\n37 1 0:31 /sub /data/sub rw - btrfs /dev/sdb rw\n")
	if !slices.Equal(mounts, []string{"/data"}) {
		t.Errorf("mounts = %v", mounts)
	}
	if got := parseBtrfsStats("[/dev/sdb].write_io_errs 2\n[/dev/sdb].read_io_errs 1\n"); got != 3 {
		t.Errorf("btrfs errors = %d", got)
	}
}

func TestStartScrubOnlyListedPools(t *testing.T) {
	var ran []string
	run := func(_ context.Context, argv ...string) ([]byte, error) { ran = argv; return nil, nil }
	pools := []Pool{{Kind: PoolZFS, Name: "tank"}}
	if err := startScrub(context.Background(), pools, PoolZFS, "other", run); !errors.Is(err, ErrUnknownPool) || ran != nil {
		t.Fatalf("unlisted pool: %v %v", err, ran)
	}
	if err := startScrub(context.Background(), pools, PoolZFS, "tank", run); err != nil || !slices.Equal(ran, []string{"zpool", "scrub", "tank"}) {
		t.Fatalf("scrub: %v %v", err, ran)
	}
}

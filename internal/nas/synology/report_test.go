package synology

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeSession struct {
	get    map[string]any
	tables map[string]map[string]any
	err    error
}

func (f fakeSession) Get([]string) (map[string]any, error) { return f.get, f.err }
func (f fakeSession) Walk(root string) (map[string]any, error) {
	return f.tables[root], f.err
}
func (fakeSession) Close() error { return nil }

func dialFake(f fakeSession) Dialer {
	return func(context.Context, Config) (Session, error) { return f, nil }
}

var testThresholds = Thresholds{DiskTempWarnC: 50, DiskTempCritC: 60, VolumeWarnPercent: 80, VolumeCritPercent: 90}

func TestReadFlagsDisksAndVolumes(t *testing.T) {
	f := fakeSession{
		get: map[string]any{oidModel: "DS920+", oidSystemStatus: int64(1), oidSystemTemp: int64(40), oidPowerStatus: int64(1)},
		tables: map[string]map[string]any{
			oidDiskTable: {
				oidDiskTable + ".12.0": "Drive 1", oidDiskTable + ".5.0": int64(1), oidDiskTable + ".6.0": int64(35), oidDiskTable + ".13.0": int64(1),
				oidDiskTable + ".12.1": "Drive 2", oidDiskTable + ".5.1": int64(1), oidDiskTable + ".6.1": int64(55),
			},
			oidRAIDTable: {
				oidRAIDTable + ".2.0": "Volume 1", oidRAIDTable + ".3.0": int64(11), oidRAIDTable + ".4.0": uint64(50), oidRAIDTable + ".5.0": uint64(100),
				oidRAIDTable + ".2.1": "Storage Pool 1", oidRAIDTable + ".3.1": int64(1), oidRAIDTable + ".4.1": uint64(0), oidRAIDTable + ".5.1": uint64(100),
			},
		},
	}
	r, err := Read(context.Background(), dialFake(f), Config{}, testThresholds)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != LevelCritical || len(r.Disks) != 2 || len(r.Volumes) != 2 {
		t.Fatalf("report = %+v", r)
	}
	if r.Disks[0].Level != LevelOK || r.Disks[1].Level != LevelWarning {
		t.Errorf("disk levels = %q %q", r.Disks[0].Level, r.Disks[1].Level)
	}
	if r.Volumes[0].Status != "degraded" || r.Volumes[0].UsedPercent != 50 || r.Volumes[1].Level != LevelOK {
		t.Errorf("volumes = %+v", r.Volumes)
	}
}

func TestReadEmptyIsUnknownAndErrorsPropagate(t *testing.T) {
	r, err := Read(context.Background(), dialFake(fakeSession{}), Config{}, testThresholds)
	if err != nil || r.Status != LevelUnknown {
		t.Fatalf("status = %q, err %v", r.Status, err)
	}
	if _, err := Read(context.Background(), dialFake(fakeSession{err: errors.New("timeout")}), Config{}, testThresholds); err == nil {
		t.Fatal("want error")
	}
}

func TestReadPartialDataIsNeverHealthy(t *testing.T) {
	status := map[string]any{oidSystemStatus: int64(1)}
	disks := map[string]any{oidDiskTable + ".12.0": "Drive 1", oidDiskTable + ".5.0": int64(1)}
	vols := map[string]any{oidRAIDTable + ".2.0": "Volume 1", oidRAIDTable + ".3.0": int64(1)}
	for name, c := range map[string]struct{ get, disks, vols map[string]any }{
		"no disks":   {status, nil, vols},
		"no volumes": {status, disks, nil},
		"no status":  {nil, disks, vols},
	} {
		f := fakeSession{get: c.get, tables: map[string]map[string]any{oidDiskTable: c.disks, oidRAIDTable: c.vols}}
		r, err := Read(context.Background(), dialFake(f), Config{}, testThresholds)
		if err != nil || r.Status != LevelUnknown || len(r.Problems) != 1 {
			t.Errorf("%s: status %q problems %v err %v", name, r.Status, r.Problems, err)
		}
	}
}

func TestConfigRequiresAuthAndPrivacy(t *testing.T) {
	ok := Config{Host: "nas.lan", Username: "u", AuthProtocol: AuthSHA, AuthPassword: strings.Repeat("a", 8), PrivProtocol: PrivAES, PrivPassword: strings.Repeat("b", 8)}
	g, err := newClient(context.Background(), ok)
	if err != nil {
		t.Fatal(err)
	}
	if g.Port != DefaultPort || g.MsgFlags&3 != 3 {
		t.Errorf("port %d flags %d, want 161 and authPriv", g.Port, g.MsgFlags)
	}
	noPriv, weak := ok, ok
	noPriv.PrivPassword = ""
	weak.AuthProtocol = "md5"
	for _, c := range []Config{noPriv, weak} {
		if _, err := newClient(context.Background(), c); err == nil {
			t.Errorf("accepted %s/%s", c.AuthProtocol, c.PrivProtocol)
		}
	}
}

package hwhealth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const sataSample = `{"json_format_version":[1,0],"smartctl":{"version":[7,4],"exit_status":0},
"device":{"name":"/dev/sda","info_name":"/dev/sda [SAT]","type":"sat","protocol":"ATA"},
"model_name":"ST4000VN008-2DR166","smart_status":{"passed":true},
"ata_smart_attributes":{"revision":10,"table":[
{"id":5,"name":"Reallocated_Sector_Ct","value":100,"worst":100,"thresh":10,"when_failed":"","raw":{"value":16,"string":"16"}},
{"id":194,"name":"Temperature_Celsius","value":34,"worst":45,"thresh":0,"raw":{"value":85899345954,"string":"34 (0 20 0 0 0)"}},
{"id":197,"name":"Current_Pending_Sector","value":100,"worst":100,"thresh":0,"raw":{"value":8,"string":"8"}}]},
"temperature":{"current":34}}`

const nvmeSample = `{"json_format_version":[1,0],"smartctl":{"version":[7,4],"exit_status":8},
"device":{"name":"/dev/nvme0n1","type":"nvme","protocol":"NVMe"},"model_name":"SAMSUNG MZVL2512HCJQ",
"smart_status":{"passed":false,"nvme":{"value":4}},
"nvme_smart_health_information_log":{"critical_warning":4,"temperature":41,"available_spare":100,
"available_spare_threshold":10,"percentage_used":97,"data_units_written":88123456,"media_errors":3,"num_err_log_entries":12},
"temperature":{"current":41}}`

const deniedSample = `{"json_format_version":[1,0],"smartctl":{"version":[7,4],
"messages":[{"string":"Smartctl open device: /dev/sda failed: Permission denied","severity":"error"}],"exit_status":2}}`

const asleepSample = `{"smartctl":{"messages":[{"string":"Device is in STANDBY mode, exit(2)"}],"exit_status":2}}`

func val(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}

func TestParseSMART(t *testing.T) {
	d := parseSMART("sda", []byte(sataSample))
	if d.Unavailable != "" || d.Passed == nil || !*d.Passed || val(d.Reallocated) != 16 || val(d.Pending) != 8 || val(d.Celsius) != 34 || d.MediaErrors != nil {
		t.Errorf("sata = %+v", d)
	}
	d = parseSMART("nvme0n1", []byte(nvmeSample))
	if d.Unavailable != "" || d.Passed == nil || *d.Passed || val(d.MediaErrors) != 3 || val(d.PercentUsed) != 97 || val(d.Celsius) != 41 || d.Pending != nil {
		t.Errorf("nvme = %+v", d)
	}
	for _, tc := range []struct{ raw, want string }{
		{deniedSample, reasonPermission},
		{asleepSample, reasonAsleep},
		{`{"smartctl":{"exit_status":4}}`, reasonNoData},
		{sataSample[:120], reasonUnreadable},
		{"smartctl: unrecognized option '--json'", reasonUnreadable},
		{`{"smart_status":{"passed":"yes"}}`, reasonUnreadable},
		{"", reasonUnreadable},
	} {
		if got := parseSMART("sda", []byte(tc.raw)); got.Unavailable != tc.want {
			t.Errorf("%.40q: reason = %q, want %q", tc.raw, got.Unavailable, tc.want)
		}
	}
}

func TestCollectSMART(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"sda", "nvme0n1", "sdb", "vda", "loop0", "md0", "dm-0"} {
		dir := filepath.Join(root, "sys/block", name)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		removable := "0"
		if name == "sdb" {
			removable = "1"
		}
		if err := os.WriteFile(filepath.Join(dir, "removable"), []byte(removable+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	got := collectSMART(context.Background(), root, func(_ context.Context, device string) ([]byte, error) {
		asked = append(asked, device)
		if device == "/dev/sda" {
			return nil, errors.New("exec failed")
		}
		return []byte(nvmeSample), errors.New("exit status 8")
	})
	if !slices.Equal(asked, []string{"/dev/nvme0n1", "/dev/sda"}) {
		t.Fatalf("asked = %v", asked)
	}
	if got.Disks[0].Unavailable != "" || got.Disks[1].Unavailable != reasonUnreadable {
		t.Errorf("disks = %+v", got.Disks)
	}
	if empty := collectSMART(context.Background(), t.TempDir(), nil); empty.Unavailable != reasonNoDisks {
		t.Errorf("empty = %+v", empty)
	}
}

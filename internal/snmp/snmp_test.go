package snmp

import (
	"strings"
	"testing"
)

type fake map[string]any

func (f fake) Get([]string) (map[string]any, error) { return f, nil }
func (f fake) Walk(root string) (map[string]any, error) {
	out := map[string]any{}
	for k, v := range f {
		if strings.HasPrefix(k, root+".") {
			out[k] = v
		}
	}
	return out, nil
}
func (fake) Close() error { return nil }

func TestRead(t *testing.T) {
	r, err := Read(fake{oidUptime: int64(12300), oidName: "sw1",
		oidIfName + ".1": "eth0", oidIfStatus + ".1": int64(1),
		oidSupplyName + ".1.1": "Black", oidSupplyMax + ".1.1": int64(200), oidSupplyNow + ".1.1": int64(30)})
	if err != nil {
		t.Fatal(err)
	}
	if r.UptimeSeconds != 123 || len(r.Interfaces) != 1 || !r.Interfaces[0].Up || r.Supplies[0].Percent != 15 {
		t.Fatalf("report = %+v", r)
	}
}

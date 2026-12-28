package platformimport

import (
	"context"
	"testing"
)

func TestEasypanelDiscover(t *testing.T) {
	d, err := EasypanelSource{Data: []byte(`{"services":[
	{"type":"app","data":{"projectName":"p","serviceName":"web","source":{"type":"image","image":"nginx:1"},
	"env":"MODE=a\nAPI_KEY=zzz","domains":[{"host":"W.example.com","port":80}]}},
	{"type":"postgres","data":{"projectName":"p","serviceName":"db","image":"postgres:16"}}]}`)}.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Apps) != 1 || len(d.Databases) != 1 || d.Databases[0].Version != "16" {
		t.Fatalf("discovery = %+v", d)
	}
	if a := d.Apps[0]; a.Port != 80 || a.Domains[0] != "w.example.com" || !a.Env[1].Secret {
		t.Fatalf("app = %+v", a)
	}
}

package platformimport

import (
	"context"
	"testing"
)

func TestECSDiscover(t *testing.T) {
	d, err := ECSSource{Data: []byte(`{"taskDefinition":{"family":"api","cpu":"1 vCPU","memory":"2 GB","containerDefinitions":[
	{"name":"web","image":"acme/api:1","portMappings":[{"containerPort":3000}],
	"environment":[{"name":"MODE","value":"prod"}],"secrets":[{"name":"DB_PASSWORD","valueFrom":"arn:aws:x"}]}]}}`)}.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Apps) != 1 {
		t.Fatalf("apps = %d", len(d.Apps))
	}
	a := d.Apps[0]
	if a.Name != "api" || a.Port != 3000 || a.MemoryBytes != 2<<30 || a.NanoCPUs != 1e9 {
		t.Fatalf("app = %+v", a)
	}
	if len(a.Env) != 2 || !a.Env[1].Secret || a.Env[1].Value != "" {
		t.Fatalf("env = %+v", a.Env)
	}
}

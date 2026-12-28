package platformimport

import (
	"context"
	"testing"
)

func TestNomadDiscover(t *testing.T) {
	d, err := NomadSource{Data: []byte(`{"Job":{"ID":"web","Type":"service","TaskGroups":[{"Name":"g","Count":3,
	"Networks":[{"DynamicPorts":[{"Label":"http","To":8000}]}],
	"Tasks":[{"Name":"srv","Driver":"docker","Config":{"image":"acme/web:2","ports":["http"]},"Env":{"MODE":"x"},"Resources":{"MemoryMB":256}}]}]}}`)}.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Apps) != 1 || d.Apps[0].Port != 8000 || d.Apps[0].Replicas != 3 || d.Apps[0].MemoryBytes != 256<<20 {
		t.Fatalf("apps = %+v", d.Apps)
	}
}

package store

import (
	"context"
	"reflect"
	"testing"
)

func TestListServiceFeedHeadsMatchesFullList(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, svc := range []DesiredService{
		{Name: "plain", Image: "img:v1", Port: 3000},
		{Name: "drained", Image: "img:v1", Port: 3000, NodeID: "n1", ReplicaNodes: []string{"n2"}, LogDrain: &LogDrain{Enabled: true}},
	} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.UpdateServiceDatabaseAttachment(ctx, "plain", &DatabaseAttachment{DatabaseName: "pg", EnvVar: "DATABASE_URL"}); err != nil {
		t.Fatal(err)
	}
	full, err := db.ListDesiredServices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	heads, err := db.ListServiceFeedHeads(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(heads) != len(full) {
		t.Fatalf("heads = %d, full = %d", len(heads), len(full))
	}
	for i, h := range heads {
		f := full[i]
		want := DesiredService{Name: f.Name, NodeID: f.NodeID, ReplicaNodes: f.ReplicaNodes, LogDrain: f.LogDrain}
		if f.DatabaseAttachment != nil {
			want.DatabaseAttachment = &DatabaseAttachment{DatabaseName: f.DatabaseAttachment.DatabaseName}
		}
		if !reflect.DeepEqual(h, want) {
			t.Errorf("head = %+v, want %+v", h, want)
		}
	}
}

package prpreview

import "testing"

func TestShapeDiff(t *testing.T) {
	added, removed := ShapeDiff(Shape(`{"a":1,"b":[{"c":"x"}]}`), Shape(`{"a":"1","b":[{"c":"y"}]}`))
	if len(added) != 1 || added[0] != "$.a:string" || len(removed) != 1 || removed[0] != "$.a:number" {
		t.Fatalf("added %v removed %v", added, removed)
	}
	if Shape("<html>") != nil {
		t.Fatal("html has no shape")
	}
}

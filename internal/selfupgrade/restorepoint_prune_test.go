package selfupgrade

import (
	"reflect"
	"testing"
)

func TestPrunePlanHonorsCountAndBytes(t *testing.T) {
	pts := []RestorePoint{{ID: "a", SizeBytes: 10}, {ID: "b", SizeBytes: 10}, {ID: "c", SizeBytes: 10}}
	if got := PrunePlan(pts, 2, 0); !reflect.DeepEqual(got, []string{"c"}) {
		t.Fatalf("count: %v", got)
	}
	if got := PrunePlan(pts, 0, 15); !reflect.DeepEqual(got, []string{"b", "c"}) {
		t.Fatalf("bytes: %v", got)
	}
}

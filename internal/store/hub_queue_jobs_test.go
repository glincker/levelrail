package store

import (
	"context"
	"testing"
)

func TestListHubActiveJobs_BoundToRunIDs(t *testing.T) {
	db := openTestDB(t)
	for _, ids := range [][]string{nil, {"missing"}} {
		got, err := db.ListHubActiveJobs(context.Background(), ids)
		if err != nil || len(got) != 0 {
			t.Fatalf("ids %v: got %v, %v", ids, got, err)
		}
	}
}

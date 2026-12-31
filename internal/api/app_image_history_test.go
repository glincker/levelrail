package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestImageHistoryPoints(t *testing.T) {
	got := imageHistoryPoints([]store.DeployImageSizePoint{
		{DeployID: "d4", Bytes: 310},
		{DeployID: "d3", Bytes: 300},
		{DeployID: "d2", Bytes: 0},
		{DeployID: "d1", Bytes: 100},
	}, 50)
	if len(got) != 3 {
		t.Fatalf("points = %+v, want the unknown size skipped", got)
	}
	if got[0].DeployID != "d1" || got[0].Grew || got[0].DeltaBytes != 0 {
		t.Errorf("first point = %+v", got[0])
	}
	if got[1].DeployID != "d3" || !got[1].Grew || got[1].DeltaBytes != 200 {
		t.Errorf("grown point = %+v", got[1])
	}
	if got[2].Grew || got[2].DeltaBytes != 10 {
		t.Errorf("small growth = %+v", got[2])
	}
}

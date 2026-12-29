package docker

import "testing"

func TestPrunableImagesLeavesForeignTaggedUsedAndProtected(t *testing.T) {
	ours := map[string]string{ImageBuiltLabel: "me"}
	recs := []ImageRecord{
		{ID: "sha256:gone", Labels: ours, Instance: "me"},
		{ID: "sha256:foreign", Instance: "me"},
		{ID: "sha256:tagged", Tags: []string{"a:1"}, Labels: ours, Instance: "me"},
		{ID: "sha256:used", Containers: 1, Labels: ours, Instance: "me"},
		{ID: "sha256:protected", Labels: ours, Instance: "me"},
		{ID: "sha256:kept", Labels: ours, Instance: "me"},
	}
	got := prunableImages(recs, []string{"sha256:protected"}, func(r ImageRecord) bool { return r.ID == "sha256:kept" })
	if len(got) != 1 || got[0].ID != "sha256:gone" {
		t.Errorf("prunable = %+v, want only the unused image we built", got)
	}
}

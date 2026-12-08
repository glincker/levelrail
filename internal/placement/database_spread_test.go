package placement

import (
	"errors"
	"testing"
)

func TestPickDatabaseCopyNode(t *testing.T) {
	node := func(id, zone string) Candidate {
		c := Candidate{ID: id, Schedulable: true, Online: true}
		if zone != "" {
			c.Labels = map[string]string{LabelZone: zone}
		}
		return c
	}
	cands := []Candidate{node("p", "a"), node("same", "a"), node("b1", "b"), node("b2", "b"), node("c1", "c"), node("bare", "")}
	primary := DatabaseHolder{NodeID: "p", Zone: "a"}

	d, err := PickDatabaseCopyNode(cands, Request{}, []DatabaseHolder{primary, {NodeID: "b1", Zone: "b"}})
	if err != nil || d.NodeID != "c1" {
		t.Fatalf("pick = %q, %v", d.NodeID, err)
	}
	_, err = PickDatabaseCopyNode(cands, Request{}, []DatabaseHolder{primary, {NodeID: "b1", Zone: "b"}, {NodeID: "c1", Zone: "c"}})
	if !errors.Is(err, ErrNoEligibleNode) {
		t.Fatalf("no zone left: %v", err)
	}
	if _, err = PickDatabaseCopyNode(cands, Request{}, []DatabaseHolder{{NodeID: "bare"}}); !errors.Is(err, ErrNoEligibleNode) {
		t.Fatalf("unknown primary zone: %v", err)
	}
}

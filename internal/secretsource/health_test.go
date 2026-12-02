package secretsource

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCheckRefs_MapsFailuresToNamedFindingsWithoutValues(t *testing.T) {
	fp := NewFake("v").Set("app/db", "pw", "hunter2-secret")
	fp.Deny("locked")
	r := NewResolver()
	if err := r.Register("v", fp); err != nil {
		t.Fatal(err)
	}
	refs := []Ref{
		{Conn: "v", Path: "app/db", Key: "pw"},
		{Conn: "v", Path: "app/moved", Key: "pw"},
		{Conn: "v", Path: "locked", Key: "pw"},
		{Conn: "gone", Path: "x", Key: "y"},
	}
	got := r.CheckRefs(context.Background(), refs)
	want := []string{HealthOK, HealthNotFound, HealthDenied, HealthUnavailable}
	for i, h := range got {
		if h.Status != want[i] || h.Ref != refs[i].String() {
			t.Errorf("ref %d = %+v, want status %s for %s", i, h, want[i], refs[i])
		}
		if strings.Contains(h.Ref+h.Status, "hunter2") {
			t.Errorf("finding leaked a value: %+v", h)
		}
	}
	fp.FailWith(errors.New("boom"))
	if st := r.CheckRefs(context.Background(), refs[:1])[0].Status; st != HealthUnavailable {
		t.Errorf("provider error status = %s, want unavailable", st)
	}
}

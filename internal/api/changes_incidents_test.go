package api

import (
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestChangesStream_IncidentStoreWriteNudges(t *testing.T) {
	f := newOrgFixture(t)
	root := openChangeStream(t, f.rt, f.root)
	f.rt.NoteStoreChange(store.ChangeIncidents)
	if got := nextChangeTopics(t, root); !reflect.DeepEqual(got, []string{"incidents"}) {
		t.Errorf("topics = %v, want [incidents]", got)
	}
}

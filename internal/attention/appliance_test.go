package attention

import "testing"

func TestApplianceItemsAreDecorated(t *testing.T) {
	for _, kind := range []string{KindProxmoxBackup, KindNASProblem, KindBMCFault, KindHostIO} {
		it := ApplianceItem(Warning, kind, "1", "box", "detail", "", nil)
		if it.ID != kind+":1" || it.Title == "" || it.Action == "" || it.Link == "" || it.Class != ClassIncident {
			t.Errorf("%s item = %+v", kind, it)
		}
	}
}

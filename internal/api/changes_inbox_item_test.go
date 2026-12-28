package api

import "testing"

func TestChangesStreamInboxItemIDsFollowTopicVisibility(t *testing.T) {
	rt, _ := newTestRouter(t)
	s, _ := rt.changes.subscribe("token:t1", 4, 1)
	for name, tc := range map[string]struct {
		abilities []string
		want      int
	}{"writer": {[]string{AbilityRead, AbilityWrite}, 1}, "read only": {[]string{AbilityRead}, 0}} {
		rt.NoteInboxItem("ah_1")
		first := <-s.ch
		f := changeFilter{abilities: tc.abilities, scope: &resourceScope{}}
		_, ev := coalesceDetails(s, f, &first, nil)
		if len(ev) != tc.want || (tc.want == 1 && ev[0].ResourceID != "ah_1") {
			t.Errorf("%s: events = %+v", name, ev)
		}
	}
}

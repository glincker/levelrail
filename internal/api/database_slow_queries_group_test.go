package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/kit/slowquery"
)

func TestWriteSlowQueryGroups_PagesShapes(t *testing.T) {
	groups := []slowquery.QueryGroup{{Query: "a", Count: 2}, {Query: "b", Count: 1}}
	for offset, want := range map[int]int{0: 1, 1: 1, 5: 0} {
		rec := httptest.NewRecorder()
		writeSlowQueryGroups(rec, groups, offset, 1)
		var out slowQueryGroupsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Groups) != want || out.Total != 2 {
			t.Errorf("offset %d = %+v, err = %v", offset, out, err)
		}
	}
}

package stacksync

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestStackSyncReportsEachRunWithPreviousStatus(t *testing.T) {
	src, sha := fixtureRepo(t, map[string]string{"infra/app.yaml": "kind: App\n"}, nil)
	ms := &memStore{recs: []store.StackSyncRecord{syncRec("infra")}}
	var shas, prevs []string
	s := &Syncer{Store: ms, Fetch: cloneFetch(src), Plan: pendingPlan,
		Report: func(_ context.Context, _ store.StackSyncRecord, prev, st store.StackSyncStatus) {
			shas, prevs = append(shas, st.LastSHA), append(prevs, prev.LastSHA)
		}}
	for range 2 {
		recs, _ := ms.ListEnabledStackSyncs(t.Context())
		s.SyncOne(t.Context(), recs[0])
	}
	if len(shas) != 2 || shas[0] != sha || prevs[0] != "" || prevs[1] != sha {
		t.Fatalf("reports shas=%v prevs=%v, want two reports and the second to see the first commit as previous", shas, prevs)
	}
}

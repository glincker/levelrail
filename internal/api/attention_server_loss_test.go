package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestServerLossItems(t *testing.T) {
	t.Parallel()
	safe := serverLossData{Items: []serverLossItem{{Name: "a", Status: proofProven}, {Name: "b", Status: proofNever}, {Name: "c", Status: proofStale}}}
	if got := serverLossItems(safe); got != nil {
		t.Fatalf("data with copies = %+v", got)
	}
	for _, status := range []string{lossNoBackup, lossLocalOnly, lossUnknown, lossHostPath, proofFailing, ""} {
		got := serverLossItems(serverLossData{Items: []serverLossItem{{App: "web", Name: "data", Status: status}}})
		if len(got) != 1 || got[0].Params["count"] != "1" {
			t.Errorf("status %q = %+v", status, got)
		}
	}
}

func TestServerLossAttentionNeedsTwoServersAndAdmin(t *testing.T) {
	rt, db, _ := newMultiNodeRouter(t)
	seedMNApp(t, db, "")
	svc, err := db.GetDesiredService(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Volumes = []store.ServiceVolume{{Name: store.ServiceVolumeName("web", "data"), ContainerPath: "/data"}}
	if err := db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	req := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/api/v1/attention/feed", nil))
	items := func(ability string) int {
		return len(rt.serverLossAttentionItems(req, []string{ability}, time.Now()))
	}
	if items(AbilityRoot) != 0 {
		t.Fatal("one server raises nothing")
	}
	seedMNNode(t, db, "n1", nil)
	if items(AbilityRoot) != 1 {
		t.Fatal("want an item for a volume with no known copy")
	}
	if items(AbilityRead) != 0 {
		t.Fatal("only an instance admin sees it")
	}
}

package buildevent

import (
	"encoding/json"
	"testing"
)

func TestProgressEventJSONGolden(t *testing.T) {
	ev := ProgressEvent{Step: "s", Cached: true, Completed: true, Error: "e", Log: "l", Stream: "stderr",
		CacheWarning: "w", Stage: "build", StageLabel: "Build", CacheState: CacheStateHit}
	got, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"Step":"s","Cached":true,"Completed":true,"Error":"e","Log":"l","Stream":"stderr","CacheWarning":"w","Stage":"build","StageLabel":"Build","CacheState":"hit"}`
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

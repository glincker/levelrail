package imagelife

import "testing"

func TestRemovalBlockNamesASleepingHolder(t *testing.T) {
	e := Entry{Containers: 1, Tags: []string{"a:1"}}
	entries := []Entry{e}
	attachApp(entries, AppState{Name: "a", LiveImage: "a:1", Sleeping: true}, 1)
	markProtection(&entries[0], 0, entries[0].CreatedAt)
	if entries[0].ProtectReason != heldForSleepReason || RemovalBlock(entries[0]) != heldForSleepReason {
		t.Fatalf("got %q", entries[0].ProtectReason)
	}
	attachApp(entries, AppState{Name: "b", LiveImage: "a:1"}, 1)
	if RemovalBlock(entries[0]) != "used by a container" {
		t.Fatalf("an awake holder wins, got %q", RemovalBlock(entries[0]))
	}
}

package tui

import (
	"slices"
	"testing"
)

func rowKeys(rows []Row) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Key
	}
	return out
}

func TestFailingRowsComeFirst(t *testing.T) {
	m := newTestModel(t, newFake(), false)
	m.apps = []AppRow{
		{Name: "a", Tone: ToneSuccess}, {Name: "b", Tone: ToneWarning},
		{Name: "c", Tone: ToneDanger}, {Name: "d", Tone: ToneNeutral},
	}
	_, rows := m.appTable()
	if got, want := rowKeys(rows), []string{"c", "b", "a", "d"}; !slices.Equal(got, want) {
		t.Errorf("apps = %v, want %v", got, want)
	}
	m.nodes = []NodeRow{
		{Name: "ok", Status: "online", Schedulable: true},
		{Name: "cordoned", Status: "online"},
		{Name: "down", Status: "offline", Schedulable: true},
	}
	_, rows = m.nodeTable()
	if got, want := rowKeys(rows), []string{"down", "cordoned", "ok"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
}

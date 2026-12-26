package hostbaseline

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDiff(t *testing.T) {
	known := func(data string) store.NodeBaselineSection {
		return store.NodeBaselineSection{Known: true, Data: json.RawMessage(data)}
	}
	unknown := store.NodeBaselineSection{}
	cases := []struct {
		name          string
		before, after store.NodeBaselineSection
		want          []SectionDiff
	}{
		{"same", known(`{"files":{"a":"1"}}`), known(`{"files":{"a":"1"}}`), nil},
		{
			"files", known(`{"files":{"a":"1","b":"2"}}`), known(`{"files":{"a":"9","c":"3"}}`),
			[]SectionDiff{{Section: "s", Added: []string{"file:c"}, Removed: []string{"file:b"}, Changed: []string{"file:a"}}},
		},
		{
			"accounts", known(`{"users":["root"],"groups":["root"],"files":{}}`), known(`{"users":["eve","root"],"groups":[],"files":{}}`),
			[]SectionDiff{{Section: "s", Added: []string{"user:eve"}, Removed: []string{"group:root"}}},
		},
		{
			"ssh keys", known(`{"users":{"root":[{"type":"ssh-ed25519","fingerprint":"SHA256:a","comment":"x"}]}}`),
			known(`{"users":{"root":[{"type":"ssh-ed25519","fingerprint":"SHA256:a","comment":"y"},{"type":"unsupported-file"}]}}`),
			[]SectionDiff{{Section: "s", Added: []string{"key:root:unsupported-file"}, Changed: []string{"key:root:SHA256:a"}}},
		},
		{"unreadable now", known(`{"files":{"a":"1"}}`), unknown, []SectionDiff{{Section: "s", Unknown: true}}},
		{"unreadable before", unknown, known(`{"files":{}}`), []SectionDiff{{Section: "s", Unknown: true}}},
		{"unreadable both", unknown, unknown, []SectionDiff{{Section: "s", Unknown: true}}},
	}
	for _, tc := range cases {
		got := Diff(store.NodeSnapshot{"s": tc.before}, store.NodeSnapshot{"s": tc.after})
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: diff = %+v, want %+v", tc.name, got, tc.want)
		}
	}
	got := Diff(store.NodeSnapshot{}, store.NodeSnapshot{"new": known(`{"files":{}}`)})
	if len(got) != 1 || !got[0].Unknown {
		t.Errorf("section missing from the baseline = %+v, want unknown", got)
	}
}

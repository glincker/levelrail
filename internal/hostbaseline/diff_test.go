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

func TestDiffDetailsOfChangedEntries(t *testing.T) {
	section := func(uid, options string) store.NodeSnapshot {
		return store.NodeSnapshot{"accounts": {Known: true, Data: []byte(`{"users":["a"],"ids":{"a":"` + uid + `"}}`)},
			"keys": {Known: true, Data: []byte(`{"users":{"a":[{"type":"t","fingerprint":"f","options":"` + options + `"}]}}`)}}
	}
	got := Diff(section("1:1", ""), section("0:0", "abc"))
	if len(got) != 2 || len(got[0].Details) != 1 || len(got[1].Details) != 1 {
		t.Fatalf("diff = %+v", got)
	}
	if d := got[0].Details[0]; d.Old != "1:1" || d.New != "0:0" {
		t.Errorf("user detail = %+v", d)
	}
	if d := got[1].Details[0]; !d.OptionsChanged || d.Old != "" || d.New != "" {
		t.Errorf("key detail = %+v", d)
	}
}

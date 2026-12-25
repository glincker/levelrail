package catalog

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// template_added.json maps a template id to the first release that shipped it.
// It is written by scripts/gen-template-updated from release tags, never by hand.
//
//go:embed template_added.json
var templateAddedJSON []byte

var templateAdded = func() map[string]string {
	out := map[string]string{}
	if err := json.Unmarshal(templateAddedJSON, &out); err != nil {
		panic("catalog: template_added.json: " + err.Error())
	}
	return out
}()

// AddedIn returns the release that first shipped t and whether that is the
// running one. An entry with no record is in no release yet, so the build that
// carries it is its first. Entries without a manifest are never recorded.
func AddedIn(t Template, running string) (release string, isNew bool) {
	return addedIn(templateAdded, t, running)
}

func addedIn(recorded map[string]string, t Template, running string) (string, bool) {
	if t.Manifest == nil {
		return "", false
	}
	base, _, _ := strings.Cut(strings.TrimPrefix(running, "v"), "-")
	if v, ok := recorded[t.ID]; ok {
		return v, v == base
	}
	if base == "" || base == "dev" {
		return "", true
	}
	return base, true
}

package hostbaseline

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// SectionDiff is how one section moved from the accepted snapshot to the latest one.
type SectionDiff struct {
	Section string `json:"section"`
	// Unknown means either side could not be read, so nothing is claimed about changes.
	Unknown bool         `json:"unknown,omitempty"`
	Added   []string     `json:"added,omitempty"`
	Removed []string     `json:"removed,omitempty"`
	Changed []string     `json:"changed,omitempty"`
	Details []ItemDetail `json:"details,omitempty"`
}

// ItemDetail says how a changed entry moved. Old and New are uid:gid for users and gid:members for groups.
type ItemDetail struct {
	Item           string `json:"item"`
	Old            string `json:"old,omitempty"`
	New            string `json:"new,omitempty"`
	OptionsChanged bool   `json:"options_changed,omitempty"`
}

// sectionData is the union of the collectors' shapes. Users is a list for accounts and a map for ssh keys.
type sectionData struct {
	Files  map[string]string `json:"files"`
	Users  json.RawMessage   `json:"users"`
	Groups []string          `json:"groups"`
	// IDs and Members hold what is known about each account name.
	IDs     map[string]string `json:"ids"`
	Members map[string]string `json:"members"`
}

// Diff returns the sections that differ or cannot be compared, ordered by name.
func Diff(accepted, latest store.NodeSnapshot) []SectionDiff {
	// ref: b244837408ed
	names := slices.Collect(maps.Keys(accepted))
	names = slices.AppendSeq(names, maps.Keys(latest))
	slices.Sort(names)
	var out []SectionDiff
	for _, name := range slices.Compact(names) {
		before, okBefore := sectionItems(accepted[name])
		after, okAfter := sectionItems(latest[name])
		if !okBefore || !okAfter {
			out = append(out, SectionDiff{Section: name, Unknown: true})
			continue
		}
		d := SectionDiff{Section: name}
		for _, item := range slices.Sorted(maps.Keys(after)) {
			old, had := before[item]
			switch {
			case !had:
				d.Added = append(d.Added, item)
			case old != after[item]:
				d.Changed = append(d.Changed, item)
				if detail, ok := itemDetail(item, old, after[item]); ok {
					d.Details = append(d.Details, detail)
				}
			}
		}
		for _, item := range slices.Sorted(maps.Keys(before)) {
			if _, has := after[item]; !has && !keysUnreadable(after, item) {
				d.Removed = append(d.Removed, item)
			}
		}
		if len(d.Added)+len(d.Removed)+len(d.Changed) > 0 {
			out = append(out, d)
		}
	}
	return out
}

// itemDetail never returns file or key content: files and key options are only known as hashes.
func itemDetail(item, before, after string) (ItemDetail, bool) {
	switch {
	case strings.HasPrefix(item, "user:"), strings.HasPrefix(item, "group:"):
		return ItemDetail{Item: item, Old: before, New: after}, true
	case strings.HasPrefix(item, "key:") && !slices.Equal(keyOptions(before), keyOptions(after)):
		return ItemDetail{Item: item, OptionsChanged: true}, true
	}
	return ItemDetail{}, false
}

// keyOptions is the options hash that ends each line of a key item.
func keyOptions(value string) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(value, "\n"), "\n") {
		out = append(out, line[strings.LastIndexByte(line, ' ')+1:])
	}
	slices.Sort(out)
	return out
}

func keyItem(user, id string) string { return "key:" + user + ":" + id }

// keysUnreadable reports that item is a key of a user whose key file cannot be read, so its removal is not proven.
func keysUnreadable(items map[string]string, item string) bool {
	f := strings.SplitN(item, ":", 3)
	if len(f) < 3 || f[0] != "key" {
		return false
	}
	_, marked := items[keyItem(f[1], keyFileUnreadable)]
	return marked
}

// sectionItems flattens a section into named items and their values; false means it cannot be compared.
func sectionItems(s store.NodeBaselineSection) (map[string]string, bool) {
	var data sectionData
	if !s.Known || json.Unmarshal(s.Data, &data) != nil {
		return nil, false
	}
	items := map[string]string{}
	for file, hash := range data.Files {
		items["file:"+file] = hash
	}
	for _, g := range data.Groups {
		items["group:"+g] = data.Members[g]
	}
	if len(data.Users) == 0 {
		return items, true
	}
	var names []string
	if json.Unmarshal(data.Users, &names) == nil {
		for _, n := range names {
			items["user:"+n] = data.IDs[n]
		}
		return items, true
	}
	var keys map[string][]sshKey
	if json.Unmarshal(data.Users, &keys) != nil {
		return nil, false
	}
	for user, list := range keys {
		for _, k := range list {
			id := k.Fingerprint
			if id == "" {
				id = k.Type
			}
			// The same key twice keeps both lines, so a copy without its restrictions shows.
			items[keyItem(user, id)] += k.Type + " " + k.Comment + " " + k.Options + "\n"
		}
	}
	return items, true
}

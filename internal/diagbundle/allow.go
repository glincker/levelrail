package diagbundle

// NotShown replaces a value that is set but not on an allowlist.
const NotShown = "[set]"

// Setting kinds whose values cannot carry a credential.
var safeSettingKinds = map[string]bool{"bool": true, "int": true, "duration": true}

var nodeFields = []string{"id", "name", "status", "schedulable", "accepts_app_workloads", "accepts_build_workloads", "region", "provider", "zone", "created_at", "joined_at", "last_seen_at", "offline_since", "build_trust", "is_local", "resource_count"}

// ScrubNodes keeps only the listed node fields, so a shared bundle does not map the fleet.
func ScrubNodes(v any) (any, error) {
	// ref: e92b05e681b3
	tree, err := toTree(v)
	if err != nil {
		return nil, err
	}
	list, _ := tree.([]any)
	out := make([]any, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		kept := map[string]any{}
		for _, k := range nodeFields {
			if val, ok := m[k]; ok {
				kept[k] = val
			}
		}
		out = append(out, kept)
	}
	return out, nil
}

// ScrubSettings keeps the value of bool, int and duration settings; any other value only shows as set.
func ScrubSettings(v any) (any, error) {
	tree, err := toTree(v)
	if err != nil {
		return nil, err
	}
	root, _ := tree.(map[string]any)
	list, _ := root["settings"].([]any)
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		kind, _ := m["kind"].(string)
		if safeSettingKinds[kind] && m["sensitive"] != true {
			continue
		}
		for _, k := range []string{"value", "default", "env_seed_clamped"} {
			if val, ok := m[k]; ok && !isEmpty(val) {
				m[k] = NotShown
			}
		}
	}
	return tree, nil
}

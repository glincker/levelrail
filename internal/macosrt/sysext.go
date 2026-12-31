package macosrt

import "strings"

// SystemExtension is a security tool or network filter macOS has loaded.
type SystemExtension struct {
	Name     string
	BundleID string
	// Kind is "endpoint security" or "network filter".
	Kind string
	// Waiting means it is installed and waits for someone to approve it.
	Waiting bool
}

var extensionKinds = map[string]string{
	"com.apple.system_extension.endpoint_security": "endpoint security",
	"com.apple.system_extension.network_extension": "network filter",
}

// ParseSystemExtensions reads "systemextensionsctl list", keeping only the two kinds that can slow
// or block the VM.
func ParseSystemExtensions(out string) []SystemExtension {
	// ref: 3027b3242287
	var found []SystemExtension
	kind := ""
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(line, "--- "); ok {
			id, _, _ := strings.Cut(rest, " ")
			kind = extensionKinds[id]
			continue
		}
		f := strings.Split(line, "\t")
		if kind == "" || len(f) < 6 {
			continue
		}
		state := f[len(f)-1]
		waiting := strings.Contains(state, "waiting for user")
		if !waiting && !strings.Contains(state, "activated enabled") {
			continue
		}
		id, _, _ := strings.Cut(f[3], " ")
		found = append(found, SystemExtension{Name: strings.TrimSpace(f[4]), BundleID: id, Kind: kind, Waiting: waiting})
	}
	return found
}

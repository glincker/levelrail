// Package drift turns observations about saved and live state into findings.
// It only compares: nothing here reads a store or changes a resource.
package drift

// Resource kinds a finding can name.
const (
	ResourceApp    = "app"
	ResourceDomain = "domain"
)

// Finding classes, matching the ones the drift judge reads.
const (
	ClassRuntime = "runtime"
	ClassRoute   = "route"
	ClassUnknown = "unknown"
)

// Fix is the existing API call that clears a finding.
type Fix struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

// Finding is one difference between what is saved and what is live. Keys holds
// names only, never values or value hashes.
type Finding struct {
	ID          string   `json:"id"`
	Class       string   `json:"class"`
	Kind        string   `json:"kind"`
	Resource    string   `json:"resource"`
	App         string   `json:"app,omitempty"`
	Reason      string   `json:"reason"`
	Explanation string   `json:"explanation"`
	Keys        []string `json:"keys,omitempty"`
	Detail      string   `json:"detail,omitempty"`
	Since       string   `json:"since,omitempty"`
	Fix         *Fix     `json:"fix,omitempty"`
}

// ref: a12f6c444382

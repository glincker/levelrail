package hostpatch

// The only verbs a node agent accepts. There is no command or package field on purpose.
const (
	VerbPreview = "preview"
	VerbApply   = "apply"
	VerbStatus  = "status"
)

// Run states reported by a node.
const (
	RunRunning   = "running"
	RunSucceeded = "succeeded"
	RunFailed    = "failed"
)

// Refusal codes a node answers with instead of acting.
const (
	CodeDisabled         = "os_updates_disabled"
	CodeUnsupported      = "patch_unsupported"
	CodeNoManager        = "patch_manager_unsupported"
	CodeBusy             = "patch_in_progress"
	CodeStale            = "preview_stale"
	CodeNothing          = "nothing_to_apply"
	CodeNeedsSystemd     = "runtime_upgrade_needs_systemd"
	CodeMismatch         = "preview_mismatch"
	CodeSimulationFailed = "simulation_failed"
)

// Request is everything the control plane may tell a node about an OS update.
type Request struct {
	Verb        string `json:"verb"`
	IncludeAll  bool   `json:"include_all,omitempty"`
	Refresh     bool   `json:"refresh,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	RunID       string `json:"run_id,omitempty"`
	OutputLines int    `json:"output_lines,omitempty"`
}

// Plan is what an apply would install, computed on the node.
type Plan struct {
	Manager           string    `json:"manager"`
	Packages          []Package `json:"packages"`
	Held              []Package `json:"held"`
	OtherAvailable    int       `json:"other_available"`
	RebootRequiredNow bool      `json:"reboot_required_now"`
	RebootLikely      bool      `json:"reboot_likely"`
	Fingerprint       string    `json:"fingerprint"`
}

// Counts is what is still pending after a run.
type Counts struct {
	Total    int `json:"total"`
	Security int `json:"security"`
}

// Run is the state of one install on a node.
type Run struct {
	ID             string  `json:"id"`
	Status         string  `json:"status"`
	ExitCode       int     `json:"exit_code"`
	Error          string  `json:"error,omitempty"`
	OutputTail     string  `json:"output_tail,omitempty"`
	RebootRequired bool    `json:"reboot_required,omitempty"`
	After          *Counts `json:"after,omitempty"`
}

// Response carries a refusal code, or the plan or run asked for.
type Response struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Plan    *Plan  `json:"plan,omitempty"`
	Run     *Run   `json:"run,omitempty"`
}

// ref: 6c6ed2914706

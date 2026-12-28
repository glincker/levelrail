package offlinedrive

import (
	"encoding/json"
	"os"
	"time"
)

// requests carries "copy now" asks to the running loop, so only that loop ever touches the drive.
var requests = make(chan struct{}, 1)

// RequestPass asks the running loop for a pass now; extra asks collapse into one.
func RequestPass() {
	// ref: 95b8c59f8603
	select {
	case requests <- struct{}{}:
	default:
	}
}

// PassRequested is what the loop waits on beside its timer.
func PassRequested() <-chan struct{} { return requests }

// LastSeen reads when the drive at path was last mounted, zero when unknown.
func LastSeen(stateFile, path string) time.Time {
	raw, err := os.ReadFile(stateFile) //nolint:gosec // fixed file in the server's own data folder
	if err != nil {
		return time.Time{}
	}
	var st state
	if json.Unmarshal(raw, &st) != nil || st.Path != path {
		return time.Time{}
	}
	return st.LastSeen
}

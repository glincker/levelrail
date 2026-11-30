package cliupdate

import (
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// RecordServerVersion remembers the version a server reported, keyed by its URL.
func RecordServerVersion(dir, serverURL, ver string) {
	// The version can come from a JSON body, so escapes and long text are dropped before they are saved.
	ver = apiclient.CleanServerVersion(ver)
	if dir == "" || serverURL == "" || ver == "" {
		return
	}
	path := filepath.Join(dir, stateFile)
	st := readState(path)
	if st.ServerVersions[serverURL] == ver {
		return
	}
	if st.ServerVersions == nil {
		st.ServerVersions = map[string]string{}
	}
	st.ServerVersions[serverURL] = ver
	writeState(path, st)
}

// ServerVersionFor returns the last version recorded for serverURL, or "".
func ServerVersionFor(dir, serverURL string) string {
	if dir == "" {
		return ""
	}
	// Cleaned on read too, so a file written by an older build cannot reach the terminal.
	return apiclient.CleanServerVersion(readState(filepath.Join(dir, stateFile)).ServerVersions[serverURL])
}

// SkewDue reports whether the warning for key was not shown within every, and marks it shown when so.
func SkewDue(dir, key string, every time.Duration, now func() time.Time) bool {
	if dir == "" || every <= 0 {
		return false
	}
	if now == nil {
		now = time.Now
	}
	path := filepath.Join(dir, stateFile)
	st := readState(path)
	t := now()
	if last, ok := st.SkewShown[key]; ok && t.Sub(last) < every {
		return false
	}
	if st.SkewShown == nil {
		st.SkewShown = map[string]time.Time{}
	}
	st.SkewShown[key] = t
	writeState(path, st)
	return true
}

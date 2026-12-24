package diskfree

import "path/filepath"

// SameDevice reports whether b is on a's filesystem. A path not created yet is
// judged by its nearest parent, and an unreadable one counts as the same.
func SameDevice(a, b string) bool {
	// ref: b4e29637ffdb
	da, ok := nearestDevice(a)
	if !ok {
		return true
	}
	db, ok := nearestDevice(b)
	return !ok || da == db
}

func nearestDevice(path string) (uint64, bool) {
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		if d, ok := deviceOf(p); ok {
			return d, true
		}
		if filepath.Dir(p) == p {
			return 0, false
		}
	}
}

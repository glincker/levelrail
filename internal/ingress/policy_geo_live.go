package ingress

import (
	"os"
	"strconv"
	"sync"
)

var liveGeoDB struct {
	mu  sync.Mutex
	sig string
}

// UseGeoDatabase points the process-wide resolver at a saved database path and reloads it when the
// path or the file changes. saved false goes back to the environment seed. It is cheap when nothing changed.
func UseGeoDatabase(path string, saved bool) {
	// ref: 536f93801a4d
	sig := ""
	if saved {
		sig = "saved:" + path
		if st, err := os.Stat(path); err == nil {
			sig += ":" + strconv.FormatInt(st.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(st.Size(), 10)
		}
	}
	liveGeoDB.mu.Lock()
	defer liveGeoDB.mu.Unlock()
	if sig == liveGeoDB.sig {
		return
	}
	liveGeoDB.sig = sig
	SetDefaultGeoResolver(NewGeoResolver(func(name string) string {
		if saved && name == EnvGeoIPDB {
			return path
		}
		return os.Getenv(name)
	}))
}

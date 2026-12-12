package homeimport

import (
	"os"
	"sort"
)

// prepCasaOS reads the x-casaos metadata and sets the variables CasaOS fills
// in when it installs an app: $AppID, $PUID, $PGID and $TZ.
func (w *work) prepCasaOS() {
	// ref: 5678503caeb9
	if n, _ := w.top["name"].(string); n != "" {
		w.id = n
	}
	meta, _ := w.top["x-casaos"].(map[string]any)
	if meta == nil {
		w.warn("no_metadata", "", "no x-casaos block: this may be a plain compose file, the web port is unknown", false)
	}
	w.title = localized(meta["title"])
	w.main, _ = meta["main"].(string)
	w.webPort, _ = asInt(meta["port_map"])
	w.vars["AppID"] = w.id
	w.assumed["PUID"] = "1000"
	w.assumed["PGID"] = "1000"
	w.assumed["TZ"] = "UTC"
	if tz := os.Getenv("TZ"); tz != "" {
		w.assumed["TZ"] = tz
	}
}

// localized picks the English text of a CasaOS language map, else the first by key.
func localized(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		for _, k := range []string{"en_us", "en_US", "en"} {
			if s, ok := t[k].(string); ok {
				return s
			}
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if s, ok := t[k].(string); ok {
				return s
			}
		}
	}
	return ""
}

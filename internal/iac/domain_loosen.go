package iac

import (
	"slices"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// domainLoosens judges the sections with their own file types; edge sections carry their own.
var domainLoosens = map[string]loosensFunc{
	sectionRedirects: redirectsLoosens,
	sectionHeaders:   headersLoosens,
}

// protects reports whether dropping the declared section would weaken the host.
func protects(loosens loosensFunc, want map[string]any) bool {
	// ref: 7b63f2aa3e19
	return loosens != nil && want != nil && !cleared(want) && loosens(want, nil) != ""
}

// declaresProtection reports whether a Domain document asks for any protection.
func declaresProtection(r *Resource) bool {
	declared := func(section string, loosens loosensFunc) bool {
		want, _ := r.Fields[section].(map[string]any)
		return protects(loosens, want)
	}
	for i := range edgeSections {
		if declared(edgeSections[i].name, edgeSections[i].loosens) {
			return true
		}
	}
	for section, loosens := range domainLoosens {
		if declared(section, loosens) {
			return true
		}
	}
	return false
}

func limitsLoosens(have, want map[string]any) string {
	switch {
	case have == nil:
		return ""
	case want == nil:
		return "the request limits are removed"
	case raised(have, want, "maxBodyBytes"), raised(have, want, "readTimeoutSeconds"), raised(have, want, "writeTimeoutSeconds"):
		return "a request limit is raised or removed"
	}
	return ""
}

func redirectsLoosens(have, want map[string]any) string {
	if have["forceHttps"] == true && want["forceHttps"] != true {
		return "plain http requests are no longer sent to https"
	}
	return ""
}

func headersLoosens(have, want map[string]any) string {
	oldSec, _ := have["security"].(map[string]any)
	newSec, _ := want["security"].(map[string]any)
	if securityLoosens(oldSec, newSec) {
		return "a browser security header is removed or relaxed"
	}
	oldCORS, _ := have["cors"].(map[string]any)
	newCORS, _ := want["cors"].(map[string]any)
	if corsLoosens(oldCORS, newCORS) {
		return "more cross origin requests are allowed"
	}
	return ""
}

func securityLoosens(have, want map[string]any) bool {
	for _, k := range []string{"hsts", "hstsIncludeSubdomains", "contentTypeOptions"} {
		if have[k] == true && want[k] != true {
			return true
		}
	}
	for _, k := range []string{"referrerPolicy", "permissionsPolicy"} {
		if textOf(have, k) != "" && textOf(want, k) == "" {
			return true
		}
	}
	age := func(m map[string]any) float64 {
		if n := numberOf(m, "hstsMaxAge"); n > 0 {
			return n
		}
		return trafficpolicy.DefaultHSTSMaxAge
	}
	frames := []string{"", "SAMEORIGIN", "DENY"}
	return have["hsts"] == true && age(want) < age(have) ||
		slices.Index(frames, textOf(want, "frameOptions")) < slices.Index(frames, textOf(have, "frameOptions"))
}

// corsLoosens compares two CORS blocks. An empty method list means the ingress
// defaults and an empty header list means any header.
func corsLoosens(have, want map[string]any) bool {
	if have == nil || want == nil {
		return false
	}
	methods := func(m map[string]any) map[string]any {
		if list := stringList(m["methods"]); len(list) > 0 {
			return m
		}
		return map[string]any{"methods": []string{"GET", "HEAD", "POST"}}
	}
	named := len(stringList(have["headers"])) > 0
	return !slices.Contains(stringList(have["origins"]), "*") && gained(have, want, "origins") ||
		gained(methods(have), methods(want), "methods") ||
		named && (len(stringList(want["headers"])) == 0 || gained(have, want, "headers")) ||
		gained(have, want, "exposeHeaders") ||
		have["credentials"] != true && want["credentials"] == true ||
		have["preflight"] != true && want["preflight"] == true
}

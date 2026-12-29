package ingress

import "github.com/glincker/levelrail/internal/wellknown"

// WellKnownFile is one operator-set security.txt or app link file on a domain.
type WellKnownFile struct {
	App     string
	Host    string
	Kind    string
	Content string
}

// prependWellKnown puts the file routes ahead of every host route, so they are
// public: no app auth, WAF, maintenance page or wake applies to them. Only a
// host this config routes and the app still owns is served; sort with exactHostsFirst.
func prependWellKnown(routes []Route, files []WellKnownFile, routed []string, owners map[string]string) []Route {
	// ref: 871e00f9f5d5
	if len(files) == 0 {
		return routes
	}
	live := make(map[string]bool, len(routed))
	for _, h := range routed {
		live[h] = true
	}
	out := make([]Route, 0, len(files)+len(routes))
	for _, f := range files {
		paths := wellknown.Paths(f.Kind)
		if paths == nil || !live[f.Host] || owners[f.Host] != f.App || !hostMatcherSafe(f.Host) {
			continue
		}
		out = append(out, Route{
			Match: []Matcher{{Host: []string{f.Host}, Path: paths}},
			Handle: []any{StaticResponseHandler{
				Handler:    "static_response",
				StatusCode: 200,
				Body:       escapePlaceholders(f.Content),
				Headers: map[string][]string{
					"Content-Type":           {wellknown.ContentType(f.Kind)},
					"X-Content-Type-Options": {"nosniff"},
				},
			}},
		})
	}
	return append(out, routes...)
}

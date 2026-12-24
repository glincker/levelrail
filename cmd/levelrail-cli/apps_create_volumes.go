package main

import (
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

var volumeNameStrip = regexp.MustCompile(`[^a-z0-9]+`)

// volumeNameFromPath mirrors the dashboard's default: "/var/lib/data" becomes "data".
func volumeNameFromPath(p string) string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	name := strings.Trim(volumeNameStrip.ReplaceAllString(strings.ToLower(parts[len(parts)-1]), "-"), "-")
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return strings.TrimSuffix("data-"+name, "-")
	}
	return name
}

// parseVolumeFlags reads --volume NAME:/path (or just /path) values.
func parseVolumeFlags(values []string) ([]spec.Volume, error) {
	out := make([]spec.Volume, 0, len(values))
	for _, v := range values {
		name, p, found := strings.Cut(v, ":")
		if !found {
			name, p = "", v
		}
		if !strings.HasPrefix(p, "/") || strings.Contains(p, ":") || len(p) < 2 {
			return nil, newValidationError("--volume %q: want NAME:/absolute/path or /absolute/path", v)
		}
		if name == "" {
			name = volumeNameFromPath(p)
		}
		out = append(out, spec.Volume{Name: name, Path: p})
	}
	return out, nil
}

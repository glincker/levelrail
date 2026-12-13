// Package forgepreset holds hosted forges that reuse another provider's client with a fixed host.
package forgepreset

import (
	"net/url"
	"strings"
)

// Preset is a hosted instance of a self-hostable forge: it records under Kind
// and always talks to InstanceURL, so no client code is copied per host.
type Preset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	InstanceURL string `json:"instance_url"`
	APIBase     string `json:"api_base"`
}

// Host returns the lowercase host of the preset's instance URL.
func (p Preset) Host() string {
	// ref: 2ff5dbd2d407
	u, err := url.Parse(p.InstanceURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

var presets = []Preset{
	{ID: "codeberg", Name: "Codeberg", Kind: "forgejo", InstanceURL: "https://codeberg.org", APIBase: "https://codeberg.org/api/v1"},
}

// All returns the presets in display order.
func All() []Preset { return append([]Preset(nil), presets...) }

// Lookup finds a preset by its id.
func Lookup(id string) (Preset, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, p := range presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// ForHost finds the preset that owns a host such as "codeberg.org".
func ForHost(host string) (Preset, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	for _, p := range presets {
		if p.Host() == host {
			return p, true
		}
	}
	return Preset{}, false
}

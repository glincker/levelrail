package domainconnect

import (
	"embed"
	"encoding/json"
	"fmt"
)

// Draft Domain Connect templates for a later pull request to the public
// templates repository. They are kept here only and are not used at runtime.
//
//go:embed templates/*.json
var templateFS embed.FS

// DraftTemplate returns the parsed draft for a service id.
func DraftTemplate(serviceID string) (map[string]any, error) {
	b, err := templateFS.ReadFile("templates/levelrail.com." + serviceID + ".json")
	if err != nil {
		return nil, fmt.Errorf("domainconnect: no draft template %q", serviceID)
	}
	var m map[string]any
	return m, json.Unmarshal(b, &m)
}

package api

import "encoding/json"

// shellLiveSlim names the bundled paths whose body is cut to what the shell
// reads. A path with other readers must also be in the client's slim list.
var shellLiveSlim = map[string]func(json.RawMessage) (json.RawMessage, bool){
	"/api/v1/system/doctor":                 slimDoctorBody,
	"/api/v1/apps?status=failing&limit=100": slimFailingAppsBody,
	"/api/v1/changelog":                     slimChangelogBody,
}

// slimChangelogBody keeps only the latest release's notes: older entries are
// read for their version alone (the unread badge).
func slimChangelogBody(body json.RawMessage) (json.RawMessage, bool) {
	var in changelogResource
	if json.Unmarshal(body, &in) != nil {
		return nil, false
	}
	for i := 1; i < len(in.Entries); i++ {
		in.Entries[i].Bullets = []string{}
	}
	out, err := json.Marshal(in)
	return out, err == nil
}

type slimDoctorCheck struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Class   string `json:"class,omitempty"`
}

// slimDoctorBody keeps only failing or warning checks and the fields the
// shell derives its issues from; the full report stays on its own endpoint.
func slimDoctorBody(body json.RawMessage) (json.RawMessage, bool) {
	// ref: 6626f7a13fd6
	var in struct {
		OK       bool              `json:"ok"`
		Checks   []slimDoctorCheck `json:"checks"`
		Silenced int               `json:"silenced,omitempty"`
	}
	if json.Unmarshal(body, &in) != nil {
		return nil, false
	}
	kept := make([]slimDoctorCheck, 0, len(in.Checks))
	for _, c := range in.Checks {
		if c.Status == doctorStatusFail || c.Status == doctorStatusWarn {
			kept = append(kept, c)
		}
	}
	in.Checks = kept
	out, err := json.Marshal(in)
	return out, err == nil
}

type slimApp struct {
	Name   string          `json:"name"`
	Status json.RawMessage `json:"status"`
}

// slimFailingAppsBody keeps each failing app's name and status summary.
func slimFailingAppsBody(body json.RawMessage) (json.RawMessage, bool) {
	var in []slimApp
	if json.Unmarshal(body, &in) != nil {
		return nil, false
	}
	if in == nil {
		in = []slimApp{}
	}
	out, err := json.Marshal(in)
	return out, err == nil
}

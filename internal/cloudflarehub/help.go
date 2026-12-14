package cloudflarehub

// Permission is one recommended token permission.
type Permission struct {
	Name     string   `json:"name"`
	Optional bool     `json:"optional"`
	Features []string `json:"features"`
}

// Help tells a person which token to create.
type Help struct {
	TokenURL    string       `json:"token_url"`
	Permissions []Permission `json:"recommended_permissions"`
}

// HelpData lists the recommended permissions, built from the same table the matrix uses.
func HelpData() Help {
	// ref: ae5e6bb3d729
	h := Help{TokenURL: TokensURL, Permissions: []Permission{}}
	optional := map[string]bool{FeatureSSL: true, FeatureAccess: true, FeatureWorkers: true}
	for _, d := range featureDefs {
		if d.name == FeatureZones {
			continue
		}
		h.Permissions = append(h.Permissions, Permission{Name: d.scope, Optional: optional[d.name], Features: []string{d.name}})
	}
	h.Permissions = append(h.Permissions, Permission{Name: rollScope, Optional: true, Features: []string{FeatureTokenRoll}})
	h.Permissions = append([]Permission{{Name: "Zone: Zone: Read", Features: []string{FeatureZones}}}, h.Permissions...)
	return h
}

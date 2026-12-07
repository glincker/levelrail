package apiclient

import (
	"context"
	"net/url"
)

// EffectiveAccessResource mirrors internal/api's effectiveAccessResponse.
type EffectiveAccessResource struct {
	Subject struct {
		Kind      string   `json:"kind"`
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		Revoked   bool     `json:"revoked"`
		Abilities []string `json:"abilities"`
	} `json:"subject"`
	Teams    []MyAccessTeam     `json:"teams"`
	Policies []MyAccessPolicy   `json:"policies"`
	Projects []EffectiveProject `json:"projects"`
}

// EffectiveProject is one project row of the effective access matrix.
type EffectiveProject struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	TeamID    string         `json:"team_id"`
	Role      string         `json:"role"`
	Abilities []string       `json:"abilities"`
	Why       string         `json:"why"`
	Apps      []EffectiveApp `json:"apps"`
}

// EffectiveApp is one app row under a project.
type EffectiveApp struct {
	Name      string   `json:"name"`
	Abilities []string `json:"abilities"`
	Denied    []struct {
		Ability string `json:"ability"`
		Reason  string `json:"reason"`
	} `json:"denied"`
}

// EffectiveAccess calls GET /api/v1/access/effective for a user or a token id.
func (c *Client) EffectiveAccess(ctx context.Context, userID, tokenID string) (EffectiveAccessResource, error) {
	// ref: 1c7f049a732d
	q := url.Values{}
	if userID != "" {
		q.Set("user", userID)
	}
	if tokenID != "" {
		q.Set("token", tokenID)
	}
	return getJSON[EffectiveAccessResource](ctx, c, "/api/v1/access/effective?"+q.Encode())
}

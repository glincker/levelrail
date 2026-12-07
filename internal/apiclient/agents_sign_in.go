package apiclient

import (
	"context"
	"net/http"
	"time"
)

// AgentSignInStartRequest mirrors internal/api's agentSignInStartRequest.
type AgentSignInStartRequest struct {
	Name        string   `json:"name"`
	ClientKind  string   `json:"client_kind"`
	Description string   `json:"description,omitempty"`
	Abilities   []string `json:"abilities,omitempty"`
}

// AgentSignInAgent is the agent identity a redeemed sign-in returns.
type AgentSignInAgent struct {
	ID                 string    `json:"id"`
	OwnerUserID        string    `json:"owner_user_id"`
	Name               string    `json:"name"`
	ClientKind         string    `json:"client_kind"`
	Status             string    `json:"status"`
	Abilities          []string  `json:"abilities"`
	EffectiveAbilities []string  `json:"effective_abilities"`
	ExpiresAt          time.Time `json:"expires_at"`
}

// AgentSignInResult is the approved agent and its token, shown once.
type AgentSignInResult struct {
	Agent AgentSignInAgent `json:"agent"`
	Token string           `json:"token"`
}

// StartAgentSignIn calls POST /api/v1/agents/sign-in/start. Unauthenticated: a person must approve the request.
func (c *Client) StartAgentSignIn(ctx context.Context, req AgentSignInStartRequest) (DeviceStartResponse, error) {
	// ref: 5ac75fe7c3fd
	var out DeviceStartResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/agents/sign-in/start", req, &out)
	return out, err
}

// PollAgentSignIn calls POST /api/v1/agents/sign-in/token once. Until approval it returns *APIError with
// Message authorization_pending, slow_down, access_denied or expired_token.
func (c *Client) PollAgentSignIn(ctx context.Context, deviceCode string) (AgentSignInResult, error) {
	var out AgentSignInResult
	err := c.do(ctx, http.MethodPost, "/api/v1/agents/sign-in/token", DeviceTokenRequest{DeviceCode: deviceCode}, &out)
	return out, err
}

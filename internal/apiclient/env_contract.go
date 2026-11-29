package apiclient

import (
	"context"
	"net/http"
)

// EnvContractRule is one declared key of an app's env contract.
type EnvContractRule struct {
	Key      string `json:"key"`
	Required bool   `json:"required"`
	Format   string `json:"format"`
	Secret   bool   `json:"secret"`
	Source   string `json:"source,omitempty"`
}

// EnvContractResource is the response of the contract read and write calls.
type EnvContractResource struct {
	Rules []EnvContractRule `json:"rules"`
	Mode  string            `json:"mode"`
}

// EnvContractViolation is one broken rule, never carrying a value.
type EnvContractViolation struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

// EnvContractCheckResource is the response of the contract check call.
type EnvContractCheckResource struct {
	Mode       string                 `json:"mode"`
	Violations []EnvContractViolation `json:"violations"`
}

// GetEnvContract calls GET /api/v1/apps/{name}/env/contract.
func (c *Client) GetEnvContract(ctx context.Context, name string) (EnvContractResource, error) {
	return getJSON[EnvContractResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/env/contract")
}

// PutEnvContract calls PUT /api/v1/apps/{name}/env/contract and replaces the whole contract.
func (c *Client) PutEnvContract(ctx context.Context, name string, rules []EnvContractRule) (EnvContractResource, error) {
	var out EnvContractResource
	body := map[string][]EnvContractRule{"rules": rules}
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/env/contract", body, &out)
	return out, err
}

// CheckEnvContract calls POST /api/v1/apps/{name}/env/contract/check.
func (c *Client) CheckEnvContract(ctx context.Context, name string) (EnvContractCheckResource, error) {
	var out EnvContractCheckResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/env/contract/check", nil, &out)
	return out, err
}

// EnvWantedKey is a key a repo file says the code reads. Optional keys are not checked.
type EnvWantedKey struct {
	Key      string `json:"key"`
	Optional bool   `json:"optional,omitempty"`
}

// CheckEnvContractKeys is CheckEnvContract plus a list of key names the app must also have.
func (c *Client) CheckEnvContractKeys(ctx context.Context, name string, keys []EnvWantedKey) (EnvContractCheckResource, error) {
	var out EnvContractCheckResource
	body := map[string][]EnvWantedKey{"keys": keys}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/env/contract/check", body, &out)
	return out, err
}

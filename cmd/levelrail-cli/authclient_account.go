package main

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/apiclient"
)

type deleteAccountRequest struct {
	Confirm  string `json:"confirm"`
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
	Recovery string `json:"recovery_code,omitempty"`
}

// DeleteAccount calls DELETE /api/v1/auth/account with the typed email and an inline password proof.
func (c *authSessionClient) DeleteAccount(ctx context.Context, confirm, password, code, recoveryCode string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/auth/account", deleteAccountRequest{Confirm: confirm, Password: password, Code: code, Recovery: recoveryCode}, nil)
}

type unlinkProviderRequest struct {
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
	Recovery string `json:"recovery_code,omitempty"`
}

// UnlinkProvider calls DELETE /api/v1/auth/link/{provider} with an inline password proof.
func (c *authSessionClient) UnlinkProvider(ctx context.Context, provider, password, code, recoveryCode string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/auth/link/"+apiclient.PathEscape(provider), unlinkProviderRequest{Password: password, Code: code, Recovery: recoveryCode}, nil)
}

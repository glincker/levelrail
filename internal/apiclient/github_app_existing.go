package apiclient

import (
	"context"
	"net/http"
)

// ExistingGitHubAppRequest mirrors internal/api's existingGitHubAppRequest.
type ExistingGitHubAppRequest struct {
	AppID         int64  `json:"app_id"`
	PrivateKeyPEM string `json:"private_key"`
	InstanceURL   string `json:"instance_url,omitempty"`
	Replace       bool   `json:"replace,omitempty"`
	// ConnectedAppID is the App a replace overwrites, as the preview reported it.
	ConnectedAppID int64 `json:"connected_app_id,omitempty"`
	UpdateWebhook  bool  `json:"update_webhook,omitempty"`
}

// GitHubAppPermissionGap is a permission the App lacks or holds too low.
type GitHubAppPermissionGap struct {
	Name     string `json:"name"`
	Required string `json:"required"`
	Granted  string `json:"granted,omitempty"`
}

// GitHubAppExistingInstallation is one account the App is installed on.
type GitHubAppExistingInstallation struct {
	InstallationID int64  `json:"installation_id"`
	AccountLogin   string `json:"account_login"`
	AccountType    string `json:"account_type"`
	Suspended      bool   `json:"suspended"`
	Recorded       bool   `json:"recorded"`
}

// GitHubAppExistingResource describes an App verified from its private key.
type GitHubAppExistingResource struct {
	AppID              int64                           `json:"app_id"`
	Name               string                          `json:"name"`
	Slug               string                          `json:"slug,omitempty"`
	OwnerLogin         string                          `json:"owner_login"`
	OwnerType          string                          `json:"owner_type,omitempty"`
	InstanceURL        string                          `json:"instance_url"`
	Permissions        map[string]string               `json:"permissions"`
	MissingPermissions []GitHubAppPermissionGap        `json:"missing_permissions"`
	WebhookURL         string                          `json:"webhook_url"`
	WebhookURLKnown    bool                            `json:"webhook_url_known"`
	TargetWebhookURL   string                          `json:"target_webhook_url,omitempty"`
	Installations      []GitHubAppExistingInstallation `json:"installations"`
	ConnectedAppID     int64                           `json:"connected_app_id,omitempty"`
	Connected          bool                            `json:"connected"`
	WebhookUpdated     bool                            `json:"webhook_updated"`
	Warnings           []string                        `json:"warnings,omitempty"`
}

// PreviewExistingGitHubApp verifies the key and describes the App, storing nothing.
func (c *Client) PreviewExistingGitHubApp(ctx context.Context, req ExistingGitHubAppRequest) (GitHubAppExistingResource, error) {
	var out GitHubAppExistingResource
	err := c.do(ctx, http.MethodPost, "/api/v1/github-app/existing/preview", req, &out)
	return out, err
}

// ConnectExistingGitHubApp saves an App the operator already owns.
func (c *Client) ConnectExistingGitHubApp(ctx context.Context, req ExistingGitHubAppRequest) (GitHubAppExistingResource, error) {
	var out GitHubAppExistingResource
	err := c.do(ctx, http.MethodPost, "/api/v1/github-app/existing", req, &out)
	return out, err
}

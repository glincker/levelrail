package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudConnectRequest starts a Google Drive, Dropbox or OneDrive sign-in with your own OAuth app.
type CloudConnectRequest struct {
	Provider     string `json:"provider"`
	Name         string `json:"name"`
	Folder       string `json:"folder,omitempty"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	TargetID     string `json:"target_id,omitempty"`
}

// CloudConnectStarted tells the user where to approve.
type CloudConnectStarted struct {
	Session   string `json:"session"`
	URL       string `json:"url"`
	UserCode  string `json:"user_code,omitempty"`
	PasteCode bool   `json:"paste_code"`
	ExpiresIn int    `json:"expires_in"`
}

// CloudConnectStatus is "pending" or "connected" with the target.
type CloudConnectStatus struct {
	Status string                `json:"status"`
	Target *BackupTargetResource `json:"target,omitempty"`
}

// StartCloudConnect begins the sign-in.
func (c *Client) StartCloudConnect(ctx context.Context, req CloudConnectRequest) (CloudConnectStarted, error) {
	// ref: 6e5d81de3354
	var out CloudConnectStarted
	err := c.do(ctx, http.MethodPost, "/api/v1/backup-targets/cloud/connect", req, &out)
	return out, err
}

// FinishCloudConnect polls once; code is only needed for Dropbox.
func (c *Client) FinishCloudConnect(ctx context.Context, session, code string) (CloudConnectStatus, error) {
	var out CloudConnectStatus
	err := c.do(ctx, http.MethodPost, "/api/v1/backup-targets/cloud/connect/"+url.PathEscape(session), map[string]string{"code": code}, &out)
	return out, err
}

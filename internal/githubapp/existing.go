package githubapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// AppInfo is what GET /app says about the App a private key belongs to.
type AppInfo struct {
	ID          int64
	ClientID    string
	Slug        string
	Name        string
	OwnerLogin  string
	OwnerType   string
	Permissions map[string]string
}

type appInfoResponse struct {
	ID       int64  `json:"id"`
	ClientID string `json:"client_id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Owner    struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"owner"`
	Permissions map[string]string `json:"permissions"`
}

// GetApp returns the App the JWT authenticates as.
func (c *Client) GetApp(ctx context.Context, instanceURL, appJWT string) (AppInfo, error) {
	var resp appInfoResponse
	if err := c.do(ctx, c.APIBaseURL(instanceURL), http.MethodGet, "/app", bearerPrefix+appJWT, &resp); err != nil {
		return AppInfo{}, err
	}
	return AppInfo{
		ID: resp.ID, ClientID: resp.ClientID, Slug: resp.Slug, Name: resp.Name,
		OwnerLogin: resp.Owner.Login, OwnerType: strings.ToLower(resp.Owner.Type),
		Permissions: resp.Permissions,
	}, nil
}

// GetHookConfigURL returns the App's current webhook URL.
func (c *Client) GetHookConfigURL(ctx context.Context, instanceURL, appJWT string) (string, error) {
	var resp struct {
		URL string `json:"url"`
	}
	if err := c.do(ctx, c.APIBaseURL(instanceURL), http.MethodGet, "/app/hook/config", bearerPrefix+appJWT, &resp); err != nil {
		return "", err
	}
	return resp.URL, nil
}

// UpdateHookConfig points the App's webhook at hookURL, signed with secret.
func (c *Client) UpdateHookConfig(ctx context.Context, instanceURL, appJWT, hookURL, secret string) error {
	body, err := json.Marshal(map[string]string{
		"url": hookURL, "secret": secret, "content_type": "json", "insecure_ssl": "0",
	})
	if err != nil {
		return fmt.Errorf("%s: encode hook config: %w", errPrefix, err)
	}
	return c.doJSON(ctx, c.APIBaseURL(instanceURL), http.MethodPatch, "/app/hook/config", bearerPrefix+appJWT, body, nil)
}

// ListAppInstallations lists the accounts the App is installed on. truncated
// reports that the page cap was hit, so absence from the list proves nothing.
func (c *Client) ListAppInstallations(ctx context.Context, instanceURL, appJWT string) (out []InstallationInfo, truncated bool, err error) {
	for page := 1; page <= listPageCap; page++ {
		var resp []installationResponse
		path := "/app/installations?per_page=" + strconv.Itoa(listPerPage) + "&page=" + strconv.Itoa(page)
		if err := c.do(ctx, c.APIBaseURL(instanceURL), http.MethodGet, path, bearerPrefix+appJWT, &resp); err != nil {
			return nil, false, err
		}
		for _, in := range resp {
			info := InstallationInfo{
				ID: in.ID, AppID: in.AppID,
				AccountLogin: in.Account.Login, AccountType: strings.ToLower(in.Account.Type),
			}
			if in.SuspendedAt != nil {
				info.SuspendedAt = *in.SuspendedAt
			}
			out = append(out, info)
		}
		if len(resp) < listPerPage {
			return out, false, nil
		}
	}
	return out, true, nil
}

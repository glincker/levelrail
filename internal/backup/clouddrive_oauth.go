package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	googleDeviceURL = "https://oauth2.googleapis.com/device/code"
	googleTokenURL  = "https://oauth2.googleapis.com/token" //nolint:gosec // endpoint, not a credential
	googleScope     = "https://www.googleapis.com/auth/drive.file"

	msDeviceURL = "https://login.microsoftonline.com/common/oauth2/v2.0/devicecode"
	msTokenURL  = "https://login.microsoftonline.com/common/oauth2/v2.0/token" //nolint:gosec // endpoint, not a credential
	msScope     = "Files.ReadWrite.AppFolder offline_access"

	dropboxAuthURL  = "https://www.dropbox.com/oauth2/authorize"
	dropboxTokenURL = "https://api.dropboxapi.com/oauth2/token" //nolint:gosec // endpoint, not a credential

	deviceGrant = "urn:ietf:params:oauth:grant-type:device_code"
)

func cloudTokenURL(provider string) string {
	// ref: 25bc7b136958
	switch provider {
	case CloudGDrive:
		return googleTokenURL
	case CloudOneDrive:
		return msTokenURL
	}
	return dropboxTokenURL
}

// CloudSignIn is what the user has to do to approve access.
type CloudSignIn struct {
	URL        string
	UserCode   string // empty when the provider shows a code to paste back instead
	DeviceCode string // secret, stays on the server
	ExpiresIn  time.Duration
}

// StartCloudSignIn begins a device sign-in (Google, Microsoft) or returns the consent URL (Dropbox).
// The operator registers their own OAuth app, so no redirect URL is needed.
func StartCloudSignIn(ctx context.Context, provider, clientID string) (CloudSignIn, error) {
	if provider == CloudDropbox {
		q := url.Values{"client_id": {clientID}, "response_type": {"code"}, "token_access_type": {"offline"}}
		return CloudSignIn{URL: dropboxAuthURL + "?" + q.Encode()}, nil
	}
	endpoint, scope := googleDeviceURL, googleScope
	if provider == CloudOneDrive {
		endpoint, scope = msDeviceURL, msScope
	} else if provider != CloudGDrive {
		return CloudSignIn{}, errors.New("backup: unknown cloud drive")
	}
	var out struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURL string `json:"verification_url"`
		VerificationURI string `json:"verification_uri"`
		ExpiresIn       int    `json:"expires_in"`
	}
	if err := postForm(ctx, cloudHTTPClient(), cloudSettings().Request, endpoint, url.Values{"client_id": {clientID}, "scope": {scope}}, &out); err != nil {
		return CloudSignIn{}, err
	}
	if out.VerificationURL == "" {
		out.VerificationURL = out.VerificationURI
	}
	return CloudSignIn{URL: out.VerificationURL, UserCode: out.UserCode, DeviceCode: out.DeviceCode, ExpiresIn: time.Duration(out.ExpiresIn) * time.Second}, nil
}

// FinishCloudSignIn returns the refresh token, or ErrCloudPending while the user has not approved.
// code is the device code for Google and Microsoft, the pasted code for Dropbox.
func FinishCloudSignIn(ctx context.Context, provider, clientID, clientSecret, code string) (string, error) {
	form := url.Values{"client_id": {clientID}}
	if clientSecret != "" && clientSecret != CloudNoSecret {
		form.Set("client_secret", clientSecret)
	}
	if provider == CloudDropbox {
		form.Set("grant_type", "authorization_code")
		form.Set("code", strings.TrimSpace(code))
	} else {
		form.Set("grant_type", deviceGrant)
		form.Set("device_code", code)
	}
	tok, err := postToken(ctx, cloudHTTPClient(), cloudSettings().Request, cloudTokenURL(provider), form)
	if err != nil {
		return "", err
	}
	if tok.RefreshToken == "" {
		return "", errors.New("backup: the provider returned no refresh token, check the app allows offline access")
	}
	return tok.RefreshToken, nil
}

type oauthToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

func postToken(ctx context.Context, c *http.Client, timeout time.Duration, endpoint string, form url.Values) (oauthToken, error) {
	var tok oauthToken
	err := postForm(ctx, c, timeout, endpoint, form, &tok)
	return tok, err
}

// postForm reports only the OAuth error code, never the request or the answer body.
func postForm(ctx context.Context, c *http.Client, timeout time.Duration, endpoint string, form url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("backup: cloud sign-in request failed: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	body := io.LimitReader(resp.Body, cloudMaxResponse)
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(body).Decode(&e)
		switch e.Error {
		case "authorization_pending", "slow_down":
			return ErrCloudPending
		case "invalid_grant":
			return ErrCloudAuth
		}
		if len(e.Error) > 64 {
			e.Error = ""
		}
		return fmt.Errorf("backup: cloud sign-in refused (%d %s)", resp.StatusCode, e.Error)
	}
	if err := json.NewDecoder(body).Decode(out); err != nil {
		return fmt.Errorf("backup: cloud sign-in: read answer: %w", err)
	}
	return nil
}

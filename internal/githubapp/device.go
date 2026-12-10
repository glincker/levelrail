package githubapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// Device flow: only the public client id is sent, never a client secret.
const (
	deviceCodePath  = "/login/device/code"
	deviceTokenPath = "/login/oauth/access_token" //nolint:gosec // an endpoint path, not a credential
	deviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"
	refreshGrant    = "refresh_token"

	errCodePending  = "authorization_pending"
	errCodeSlowDown = "slow_down"
	errCodeExpired  = "expired_token"
	errCodeDenied   = "access_denied"
	errCodeBadGrant = "bad_refresh_token"
)

// The device grant states a poll can end in without tokens.
var (
	ErrAuthorizationPending = errors.New("githubapp: authorization is still pending")
	ErrSlowDown             = errors.New("githubapp: polling too fast")
	ErrDeviceCodeExpired    = errors.New("githubapp: the device code expired")
	ErrAccessDenied         = errors.New("githubapp: the user denied access")
)

// DeviceCode is one started device authorization.
type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// UserToken is a user access token. A zero ExpiresAt means it does not expire.
type UserToken struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

// User is the signed in GitHub account.
type User struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

// UserRepo is one repository reachable by both the App and the signed in user.
type UserRepo struct {
	Repo
	AccountType string
}

type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresIn        int    `json:"expires_in"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (c *Client) webURL() string {
	// ref: b1371eba51be
	if c.WebURL != "" {
		return c.WebURL
	}
	return defaultInstanceURL
}

func (c *Client) postForm(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.webURL()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("%s: build request: %w", errPrefix, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return gitprovider.Execute(c.HTTP, req, errPrefix, apiName, http.MethodPost+" "+path, out)
}

// RequestDeviceCode starts a device authorization for a public client id.
func (c *Client) RequestDeviceCode(ctx context.Context, clientID string) (DeviceCode, error) {
	var out struct {
		DeviceCode
		Error string `json:"error"`
	}
	if err := c.postForm(ctx, deviceCodePath, url.Values{"client_id": {clientID}}, &out); err != nil {
		return DeviceCode{}, err
	}
	if out.Error != "" || out.DeviceCode.DeviceCode == "" {
		return DeviceCode{}, fmt.Errorf("%s: device code refused: %s", errPrefix, out.Error)
	}
	return out.DeviceCode, nil
}

// PollDeviceToken asks once whether the user has approved the device code.
func (c *Client) PollDeviceToken(ctx context.Context, clientID, deviceCode string) (UserToken, error) {
	var out tokenResponse
	err := c.postForm(ctx, deviceTokenPath, url.Values{
		"client_id": {clientID}, "device_code": {deviceCode}, "grant_type": {deviceGrantType},
	}, &out)
	if err != nil {
		return UserToken{}, err
	}
	switch out.Error {
	case "":
		return out.token()
	case errCodePending:
		return UserToken{}, ErrAuthorizationPending
	case errCodeSlowDown:
		return UserToken{}, ErrSlowDown
	case errCodeExpired:
		return UserToken{}, ErrDeviceCodeExpired
	case errCodeDenied:
		return UserToken{}, ErrAccessDenied
	}
	return UserToken{}, fmt.Errorf("%s: device token refused: %s", errPrefix, out.Error)
}

// RefreshUserToken rotates a device flow token. A rejected refresh token is
// reported as invalid_grant so callers treat it as needing a new sign in.
func (c *Client) RefreshUserToken(ctx context.Context, clientID, refreshToken string) (UserToken, error) {
	var out tokenResponse
	err := c.postForm(ctx, deviceTokenPath, url.Values{
		"client_id": {clientID}, "grant_type": {refreshGrant}, "refresh_token": {refreshToken},
	}, &out)
	if err != nil {
		return UserToken{}, err
	}
	if out.Error == errCodeBadGrant {
		return UserToken{}, &gitprovider.APIError{Prefix: errPrefix, API: apiName, StatusCode: http.StatusBadRequest, Body: "invalid_grant: " + out.Error}
	}
	if out.Error != "" {
		return UserToken{}, fmt.Errorf("%s: token refresh refused: %s", errPrefix, out.Error)
	}
	return out.token()
}

func (t tokenResponse) token() (UserToken, error) {
	if t.AccessToken == "" {
		return UserToken{}, fmt.Errorf("%s: response holds no access token", errPrefix)
	}
	u := UserToken{AccessToken: t.AccessToken, RefreshToken: t.RefreshToken}
	if t.ExpiresIn > 0 {
		u.ExpiresAt = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
	}
	return u, nil
}

func (c *Client) userGet(ctx context.Context, instanceURL, token, path string, retry gitprovider.RetryPolicy, out any) error {
	return gitprovider.WithRetry(ctx, retry, apiName, func() error {
		req, err := c.newGet(ctx, c.APIBaseURL(instanceURL), path, bearerPrefix+token)
		if err != nil {
			return err
		}
		return gitprovider.Execute(c.HTTP, req, errPrefix, apiName, http.MethodGet+" "+path, out)
	})
}

// CurrentUser returns the account a user access token belongs to.
func (c *Client) CurrentUser(ctx context.Context, instanceURL, token string) (User, error) {
	var u User
	err := c.userGet(ctx, instanceURL, token, "/user", gitprovider.RetryPolicy{}, &u)
	return u, err
}

type userInstallationsResponse struct {
	Installations []struct {
		ID      int64 `json:"id"`
		Account struct {
			Type string `json:"type"`
		} `json:"account"`
	} `json:"installations"`
}

// ListUserRepos lists the repositories inside every installation the signed in
// user can see. truncated reports that MaxItems cut the list short.
func (c *Client) ListUserRepos(ctx context.Context, instanceURL, token string, opts gitprovider.ListOptions) ([]UserRepo, bool, error) {
	var out []UserRepo
	for page := 1; page <= listPageCap; page++ {
		var insts userInstallationsResponse
		path := fmt.Sprintf("/user/installations?per_page=%d&page=%d", listPerPage, page)
		if err := c.userGet(ctx, instanceURL, token, path, opts.Retry, &insts); err != nil {
			return nil, false, err
		}
		for _, in := range insts.Installations {
			accountType := strings.ToLower(in.Account.Type)
			base := "/user/installations/" + strconv.FormatInt(in.ID, 10) + "/repositories"
			for rp := 1; rp <= listPageCap; rp++ {
				var resp listRepositoriesResponse
				if err := c.userGet(ctx, instanceURL, token, fmt.Sprintf("%s?per_page=%d&page=%d", base, listPerPage, rp), opts.Retry, &resp); err != nil {
					return nil, false, err
				}
				for _, r := range resp.Repositories {
					if opts.Reached(len(out)) {
						return out, true, nil
					}
					out = append(out, UserRepo{Repo: toRepo(r), AccountType: accountType})
				}
				if len(resp.Repositories) < listPerPage {
					break
				}
			}
		}
		if len(insts.Installations) < listPerPage {
			break
		}
	}
	return out, false, nil
}

package gitwriteback

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// forgeMaxRawFile bounds one raw file download.
const forgeMaxRawFile = 16 << 20

// forgeCall sends one JSON request to a GitLab or Gitea REST API.
func forgeCall(ctx context.Context, client *http.Client, api, token, method, url string, in, out any) error {
	req, err := forgeRequest(ctx, api, method, url, in)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return mapForgeError(gitprovider.Execute(client, req, "gitwriteback", api, method+" "+url, out))
}

// forgeRequest builds a request without a credential; in is the JSON body, if any.
func forgeRequest(ctx context.Context, api, method, url string, in any) (*http.Request, error) {
	var payload []byte
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, fmt.Errorf("gitwriteback: encode %s request: %w", api, err)
		}
		payload = b
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("gitwriteback: build %s request: %w", api, err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// noRedirects returns a copy of client that treats a redirect as the answer, so
// a token and a commit body are never sent on to another address.
func noRedirects(client *http.Client) *http.Client {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// forgeRaw downloads file bytes. Only a plain 200 counts: a sign-in page can come with another 2xx.
func forgeRaw(client *http.Client, req *http.Request, api string) ([]byte, error) {
	resp, err := client.Do(req) //nolint:gosec // the URL is built from the saved instance of this provider
	if err != nil {
		return nil, fmt.Errorf("gitwriteback: download from %s: %w", api, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, mapForgeError(gitprovider.ResponseError(resp, "gitwriteback", api))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, forgeMaxRawFile+1))
	if err != nil {
		return nil, fmt.Errorf("gitwriteback: download from %s: %w", api, err)
	}
	if len(data) > forgeMaxRawFile {
		return nil, fmt.Errorf("gitwriteback: %s file is larger than %d bytes", api, forgeMaxRawFile)
	}
	return data, nil
}

// isCommitSHA reports whether ref is a full commit id.
func isCommitSHA(ref string) bool {
	return len(ref) == 40 && strings.Trim(ref, "0123456789abcdef") == ""
}

// plainPath refuses a file or ref name that would walk the API path it is put into.
func plainPath(p string) bool {
	return !slices.ContainsFunc(strings.Split(p, "/"), func(s string) bool { return s == "" || s == "." || s == ".." })
}

// mapForgeError: unlike GitHub, these hosts answer 401 or 403 for a token that may not write.
func mapForgeError(err error) error {
	var apiErr *gitprovider.APIError
	if !errors.As(err, &apiErr) || apiErr.RateLimited {
		return err
	}
	switch apiErr.StatusCode {
	case http.StatusNotFound:
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	// Azure DevOps sends an unknown token to its sign-in page.
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusFound:
		return fmt.Errorf("%w: %w", ErrNeedsWriteApp, err)
	}
	return err
}

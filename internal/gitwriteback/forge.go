package gitwriteback

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// forgeCall sends one JSON request to a GitLab or Gitea REST API.
func forgeCall(ctx context.Context, client *http.Client, api, token, method, url string, in, out any) error {
	var payload []byte
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("gitwriteback: encode %s request: %w", api, err)
		}
		payload = b
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("gitwriteback: build %s request: %w", api, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return mapForgeError(gitprovider.Execute(client, req, "gitwriteback", api, method+" "+url, out))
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
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: %w", ErrNeedsWriteApp, err)
	}
	return err
}

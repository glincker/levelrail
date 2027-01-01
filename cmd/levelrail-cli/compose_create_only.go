package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// createOnlyError explains the server's name-taken refusal; other errors pass through.
func createOnlyError(err error, name string) error {
	// ref: 244571ecf9d5
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && strings.Contains(apiErr.Message, "name is not available") {
		return fmt.Errorf("the name %q is already taken, nothing was changed: pick another name, or to update that app on purpose run \"apps deploy-compose %s --file compose.yaml\": %w", name, name, err)
	}
	return err
}

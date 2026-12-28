package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// EnvCodeMissing is a variable the code reads and the app does not define.
type EnvCodeMissing struct {
	Key    string `json:"key"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Secret bool   `json:"secret"`
}

// EnvCodeUnused is a variable the app defines and no file names.
type EnvCodeUnused struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
}

// EnvCodeInherited is a variable the code reads that a shared scope provides.
type EnvCodeInherited struct {
	Key    string `json:"key"`
	Source string `json:"source"`
}

// EnvCodeScan mirrors internal/api's envCodeScanResponse.
type EnvCodeScan struct {
	Commit    string           `json:"commit"`
	Files     int              `json:"files"`
	Truncated bool             `json:"truncated"`
	Missing   []EnvCodeMissing `json:"missing"`
	Unused    []EnvCodeUnused  `json:"unused"`

	Inherited []EnvCodeInherited `json:"inherited"`
}

// ScanEnvCode compares the variables an app's code reads with the ones it has.
func (c *Client) ScanEnvCode(ctx context.Context, app string) (EnvCodeScan, error) {
	// ref: 8eb5894c683d
	var out EnvCodeScan
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(app)+"/env/code-scan", nil, &out)
	return out, err
}

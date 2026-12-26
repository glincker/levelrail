package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/glincker/levelrail/kit/httpx"
)

const assetRecordsPath = "/api/v1/asset-records"

// AssetRecord is what is recorded for one server or network device.
type AssetRecord struct {
	Kind          string `json:"kind"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	Serial        string `json:"serial,omitempty"`
	PurchasedOn   string `json:"purchased_on,omitempty"`
	WarrantyUntil string `json:"warranty_until,omitempty"`
	Rack          string `json:"rack,omitempty"`
	Owner         string `json:"owner,omitempty"`
	Cost          string `json:"cost,omitempty"`
	UpdatedAt     string `json:"updated_at,omitempty"`
	// ended or ending, omitted otherwise.
	WarrantyStatus string `json:"warranty_status,omitempty"`
}

// AssetImportError lists every rejected line of a CSV import. Nothing was saved.
type AssetImportError struct{ Lines []string }

func (e *AssetImportError) Error() string {
	// ref: 3ddbfa4d41f4
	return "nothing was imported:\n" + strings.Join(e.Lines, "\n")
}

// ListAssetRecords calls GET /api/v1/asset-records.
func (c *Client) ListAssetRecords(ctx context.Context) ([]AssetRecord, error) {
	out, err := getJSON[struct {
		Items []AssetRecord `json:"items"`
	}](ctx, c, assetRecordsPath)
	return out.Items, err
}

// ExportAssetRecords calls GET /api/v1/asset-records?format=csv.
func (c *Client) ExportAssetRecords(ctx context.Context) ([]byte, error) {
	return c.downloadRaw(ctx, assetRecordsPath+"?format=csv")
}

// ImportAssetRecords calls POST /api/v1/asset-records/import with a CSV body and returns the rows saved.
func (c *Client) ImportAssetRecords(ctx context.Context, csv []byte) (int, error) {
	path := assetRecordsPath + "/import"
	if !c.inProcess {
		if err := checkClientCleartext(c.baseURL, os.LookupEnv); err != nil {
			return 0, err
		}
	}
	req, err := c.newRequest(ctx, http.MethodPost, path, bytes.NewReader(csv))
	if err != nil {
		return 0, err
	}
	req.Header.Set(headerContentType, "text/csv")
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.session != nil {
		req.AddCookie(c.session)
	}
	resp, err := c.hc.Do(req) //nolint:gosec // same target as doOnce
	if err != nil {
		return 0, fmt.Errorf("request POST %s: %w%s", c.baseURL+path, err, connectHint(err))
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := httpx.ReadAll(resp.Body, httpx.MaxDownload)
	if err != nil {
		return 0, fmt.Errorf("read response body: %w", err)
	}
	var out struct {
		Imported int      `json:"imported"`
		Errors   []string `json:"errors"`
	}
	if resp.StatusCode == http.StatusUnprocessableEntity && json.Unmarshal(data, &out) == nil && len(out.Errors) > 0 {
		return 0, &AssetImportError{Lines: out.Errors}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, &APIError{StatusCode: resp.StatusCode, Message: ExtractErrorMessage(data), RetryAfter: retryAfterHeader(resp.Header), Firewall: FirewallBlockOf(resp, data)}
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return 0, fmt.Errorf("decode response: %w", err)
	}
	return out.Imported, nil
}

package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// AccessLogExport is a downloaded request search.
type AccessLogExport struct {
	Data      []byte
	Rows      int
	Truncated bool
}

// ExportAccessLog calls GET /api/v1/logs/access with format csv or ndjson and the SearchAccessLog filters.
func (c *Client) ExportAccessLog(ctx context.Context, filters url.Values, format string) (AccessLogExport, error) {
	// ref: 7e8f405e00ec
	q := url.Values{}
	for k, v := range filters {
		q[k] = v
	}
	q.Set("format", format)
	data, header, err := c.downloadRawWithHeader(ctx, "/api/v1/logs/access?"+q.Encode())
	if err != nil {
		return AccessLogExport{}, err
	}
	rows, _ := strconv.Atoi(header.Get("X-Log-Export-Rows"))
	return AccessLogExport{Data: data, Rows: rows, Truncated: header.Get("X-Log-Export-Truncated") == "true"}, nil
}

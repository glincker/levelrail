package apiclient

import (
	"context"
	"net/url"

	"github.com/glincker/levelrail/internal/badrelease"
)

// BadReleaseReport is the per release comparison for one app.
type BadReleaseReport = badrelease.Report

// BadRelease is one release in a BadReleaseReport.
type BadRelease = badrelease.Release

// FindBadRelease asks which of an app's recent releases made it worse. It changes nothing.
func (c *Client) FindBadRelease(ctx context.Context, app string) (BadReleaseReport, error) {
	// ref: 96652f252a2a
	return getJSON[BadReleaseReport](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/bad-release")
}

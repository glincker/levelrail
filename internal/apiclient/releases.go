package apiclient

import (
	"context"
	"net/http"
	"strconv"
)

// ReleaseResource is one release in GET /api/v1/apps/{name}/releases.
type ReleaseResource struct {
	ID              string `json:"id"`
	ImageRef        string `json:"image_ref"`
	Digest          string `json:"digest"`
	ShortDigest     string `json:"short_digest"`
	SourceAttemptID string `json:"source_attempt_id"`
	CreatedAt       string `json:"created_at"`
	SourceReason    string `json:"source_reason"`
}

// BindingResource is one entry of an app's binding history.
type BindingResource struct {
	ReleaseID string `json:"release_id"`
	At        string `json:"at"`
	Reason    string `json:"reason"`
	Actor     string `json:"actor"`
}

// AppReleasesResource is the list plus the app's current binding.
type AppReleasesResource struct {
	Releases         []ReleaseResource `json:"releases"`
	CurrentReleaseID string            `json:"current_release_id"`
	Bindings         []BindingResource `json:"bindings,omitempty"`
}

// ListAppReleases calls GET /api/v1/apps/{name}/releases.
// It follows X-Total-Count so a list past the server page cap is not cut off; Bindings
// come from the newest page only.
func (c *Client) ListAppReleases(ctx context.Context, name string) (AppReleasesResource, error) {
	var out AppReleasesResource
	path := "/api/v1/apps/" + PathEscape(name) + "/releases"
	for offset := 0; ; {
		var page AppReleasesResource
		url := path
		if offset > 0 {
			url += "?offset=" + strconv.Itoa(offset)
		}
		h, err := c.doHeaders(ctx, http.MethodGet, url, nil, &page)
		if err != nil {
			return AppReleasesResource{}, err
		}
		if offset == 0 {
			out = page
		} else {
			out.Releases = append(out.Releases, page.Releases...)
		}
		total, terr := strconv.Atoi(h.Get("X-Total-Count"))
		offset += len(page.Releases)
		if terr != nil || len(page.Releases) == 0 || offset >= total {
			return out, nil
		}
	}
}

// getAllPages reads a list route to the end, following offset until X-Total-Count is reached.
func getAllPages[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	var all []T
	for offset := 0; ; {
		url := path
		if offset > 0 {
			url += "?offset=" + strconv.Itoa(offset)
		}
		var page []T
		h, err := c.doHeaders(ctx, http.MethodGet, url, nil, &page)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		total, terr := strconv.Atoi(h.Get("X-Total-Count"))
		offset += len(page)
		if terr != nil || len(page) == 0 || offset >= total {
			return all, nil
		}
	}
}
